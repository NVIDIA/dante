// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func validTeardown() TeardownRequest {
	return TeardownRequest{Site: "site1", SiteConfigDir: "/var/lib/dante/ncpdk/site-config", SiteRepoDir: "/var/lib/dante/ncpdk/site",
		KubeconfigPath: "/var/lib/dante/nvke/site1.kubeconfig", PrerequisiteManifests: []Manifest{{Name: "widget-crd", Content: stubCRD}}}
}

func TestValidateTeardownRejectsUnsafeTargets(t *testing.T) {
	if err := ValidateTeardown(validTeardown()); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*TeardownRequest){
		"no site":           func(r *TeardownRequest) { r.Site = "" },
		"root dir":          func(r *TeardownRequest) { r.SiteConfigDir = "/" },
		"shallow dir":       func(r *TeardownRequest) { r.SiteRepoDir = "/var" },
		"relative kube":     func(r *TeardownRequest) { r.KubeconfigPath = "kubeconfig" },
		"bad manifest name": func(r *TeardownRequest) { r.PrerequisiteManifests[0].Name = "Bad Name" },
	} {
		req := validTeardown()
		mutate(&req)
		if err := ValidateTeardown(req); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestTeardownDryRunListsOwnedObjectsOnly(t *testing.T) {
	req := validTeardown()
	req.Purge = true
	result, err := Client{DryRun: true}.Teardown(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(result.Removed, "\n")
	if result.Validation != "dry-run" || !strings.Contains(got, GitServerUnit) ||
		!strings.Contains(got, "app.kubernetes.io/managed-by=dante,dante.nvidia.com/ncpdk-site=site1") ||
		!strings.Contains(got, "prerequisite manifest widget-crd") || !strings.Contains(got, "/var/lib/dante/ncpdk/site-config") {
		t.Fatalf("result = %+v", result)
	}
	remote := &fakeRemote{}
	if _, err := (Client{remote: remote}).Teardown(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if env := remote.env[0]; env["SITE"] != "site1" || env["PURGE"] != "true" || env["GIT_UNIT"] != GitServerUnit {
		t.Fatalf("env = %v", env)
	}
}

func (h *stubHost) deployed(t *testing.T) {
	t.Helper()
	for p, content := range map[string]string{
		filepath.Join(h.units, GitServerUnit):                         "# Managed by DANTE render-ncpdk-site: serves /x\n[Service]\n",
		filepath.Join(h.state, "active"):                              "",
		filepath.Join(h.state, "cluster-up"):                          "",
		filepath.Join(h.state, "secret-charts"):                       "",
		filepath.Join(h.state, "object-00-widget-crd.yaml"):           "",
		filepath.Join(h.dir, "ncpdk/site-config/inventory/hosts.yml"): "all: {}\n",
		filepath.Join(h.dir, "ncpdk/site/.git/HEAD"):                  "ref: refs/heads/main\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func (h *stubHost) run(extra ...string) (string, error) {
	cmd := exec.Command("bash", "-c", teardownScript)
	cmd.Env = append(append(os.Environ(), "PATH="+h.bin+":"+os.Getenv("PATH"), "STUB_STATE="+h.state, "UNIT_DIR="+h.units,
		"GIT_UNIT="+GitServerUnit, "SITE=site1", "KUBECONFIG_PATH="+filepath.Join(h.dir, "kubeconfig"),
		`MANIFESTS_JSON=[{"name":"widget-crd","content":"kind: CustomResourceDefinition\n"}]`, "PURGE=true",
		"SITE_CONFIG_DIR="+filepath.Join(h.dir, "ncpdk/site-config"), "SITE_REPO_DIR="+filepath.Join(h.dir, "ncpdk/site")), extra...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestTeardownScriptRemovesOwnedObjectsAndIsANoOpOnACleanHost(t *testing.T) {
	h := newStubHost(t)
	h.deployed(t)
	out, err := h.run()
	if err != nil {
		t.Fatalf("teardown: %v\n%s", err, out)
	}
	for _, p := range []string{filepath.Join(h.units, GitServerUnit), filepath.Join(h.state, "secret-charts"),
		filepath.Join(h.state, "object-00-widget-crd.yaml"), filepath.Join(h.dir, "ncpdk/site-config"), filepath.Join(h.dir, "ncpdk/site")} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s remains", p)
		}
	}
	log, _ := os.ReadFile(filepath.Join(h.state, "kubectl.log"))
	if !strings.Contains(string(log), "delete secret -l app.kubernetes.io/managed-by=dante,dante.nvidia.com/ncpdk-site=site1 -A") {
		t.Fatalf("kubectl.log:\n%s", log)
	}
	// Second run: nothing left to remove, and nothing else is touched.
	_ = os.Remove(filepath.Join(h.state, "systemctl.log"))
	out, err = h.run()
	if err != nil || !strings.HasSuffix(strings.TrimSpace(out), "ncpdk-teardown: done") {
		t.Fatalf("rerun: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(h.state, "systemctl.log")); err == nil {
		t.Fatal("the rerun ran systemctl on a clean host")
	}
}

func TestTeardownScriptFailsAndKeepsStateWhenStopsFail(t *testing.T) {
	h := newStubHost(t)
	h.deployed(t)
	out, err := h.run("FAIL_STOPS=1")
	if err == nil {
		t.Fatalf("teardown passed with failing stops:\n%s", out)
	}
	for _, p := range []string{filepath.Join(h.units, GitServerUnit), filepath.Join(h.state, "secret-charts"),
		filepath.Join(h.dir, "ncpdk/site-config/inventory/hosts.yml"), filepath.Join(h.dir, "ncpdk/site/.git/HEAD")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed after a failed stop", p)
		}
	}
	// The cluster objects are removed but the unit stop fails: the unit and the state stay.
	h2 := newStubHost(t)
	h2.deployed(t)
	out, err = h2.run("KUBECONFIG_PATH=", "FAIL_STOPS=1")
	if err == nil || !strings.Contains(out, "could not stop") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(h2.dir, "ncpdk/site-config")); err != nil {
		t.Fatal("state removed after the unit stop failed")
	}
}

func TestTeardownScriptLeavesForeignUnitsAndUnreachableClustersAlone(t *testing.T) {
	h := newStubHost(t)
	h.deployed(t)
	if err := os.WriteFile(filepath.Join(h.units, GitServerUnit), []byte("[Service]\nExecStart=/usr/bin/git daemon\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := h.run("KUBECONFIG_PATH=")
	if err == nil || !strings.Contains(out, "was not written by DANTE") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(h.units, GitServerUnit)); err != nil {
		t.Fatal("a foreign unit was removed")
	}
	h2 := newStubHost(t)
	h2.deployed(t)
	_ = os.Remove(filepath.Join(h2.state, "cluster-up"))
	out, err = h2.run()
	if err == nil || !strings.Contains(out, "does not answer") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(h2.state, "secret-charts")); err != nil {
		t.Fatal("state removed while the cluster was unreachable")
	}
}
