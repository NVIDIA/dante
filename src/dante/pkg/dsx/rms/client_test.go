// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

type fakeKube struct {
	objects     map[string]map[string]any
	release     bool
	manifest    string
	commands    [][]string
	inputs      [][]byte
	mutations   int
	patches     int
	failInstall bool
	dialError   error
}

func newFake() *fakeKube               { return &fakeKube{objects: map[string]map[string]any{}} }
func key(ns, kind, name string) string { return ns + "/" + kind + "/" + name }
func (f *fakeKube) Get(_ context.Context, ns, kind, name string) (map[string]any, error) {
	return f.objects[key(ns, kind, name)], nil
}
func (f *fakeKube) Apply(_ context.Context, object map[string]any) error {
	f.mutations++
	f.objects[key(fmt.Sprint(field(object, "metadata", "namespace")), strings.ToLower(fmt.Sprint(object["kind"])), fmt.Sprint(field(object, "metadata", "name")))] = object
	return nil
}
func (f *fakeKube) Delete(_ context.Context, ns, kind, name string) error {
	f.mutations++
	delete(f.objects, key(ns, kind, name))
	return nil
}
func (f *fakeKube) EnsureNamespace(context.Context, string) error        { f.mutations++; return nil }
func (f *fakeKube) WaitDeployment(context.Context, string, string) error { return nil }
func (f *fakeKube) Diagnostics(context.Context, string, string) string   { return "rms-pod: Pending" }
func (f *fakeKube) DialContext(_ context.Context, network, address string) (net.Conn, error) {
	if network != "tcp" || address != "10.152.183.20:8801" {
		return nil, fmt.Errorf("unexpected dial %s/%s", network, address)
	}
	if f.dialError != nil {
		return nil, f.dialError
	}
	a, b := net.Pipe()
	_ = b.Close()
	return a, nil
}
func (f *fakeKube) Kubectl(_ context.Context, input []byte, args ...string) ([]byte, error) {
	f.commands = append(f.commands, args)
	f.mutations++
	f.patches++
	var patch map[string]any
	if err := json.Unmarshal(input, &patch); err != nil {
		return nil, err
	}
	deployment := f.objects[key("rack-manager", "deployment", "rms-api-server")]
	spec := deployment["spec"].(map[string]any)
	spec["strategy"] = field(patch, "spec", "strategy")
	spec["template"] = field(patch, "spec", "template")
	return nil, nil
}
func (f *fakeKube) Helm(_ context.Context, input []byte, args ...string) ([]byte, error) {
	f.commands = append(f.commands, args)
	f.inputs = append(f.inputs, input)
	switch args[0] {
	case "list":
		if f.release {
			return []byte(`[{"name":"rack-manager"}]`), nil
		}
		return []byte(`[]`), nil
	case "template":
		if f.manifest != "" {
			return []byte(f.manifest), nil
		}
		return []byte(validManifest), nil
	case "upgrade":
		f.mutations++
		f.release = true
		if f.failInstall {
			return nil, errors.New("install failed")
		}
		if f.objects[key("rack-manager", "deployment", "rms-api-server")] == nil {
			f.objects[key("rack-manager", "deployment", "rms-api-server")] = ownedDeployment()
		}
		f.objects[key("rack-manager", "service", "rms-api-server")] = map[string]any{"spec": map[string]any{"clusterIP": "10.152.183.20"}}
	case "uninstall":
		f.mutations++
		f.release = false
		delete(f.objects, key("rack-manager", "deployment", "rms-api-server"))
	default:
		return nil, fmt.Errorf("unexpected Helm operation %s", args[0])
	}
	return nil, nil
}
func ownedDeployment() map[string]any {
	return map[string]any{"metadata": map[string]any{"annotations": map[string]any{"meta.helm.sh/release-name": "rack-manager", "meta.helm.sh/release-namespace": "rack-manager"}}, "spec": map[string]any{"replicas": 1}}
}
func ownedFake() *fakeKube {
	f := newFake()
	f.release = true
	f.objects[key("rack-manager", "configmap", markerName("rack-manager"))] = marker("rack-manager", "rack-manager")
	f.objects[key("rack-manager", "deployment", "rms-api-server")] = ownedDeployment()
	return f
}
func labRequest() DeployRequest {
	return DeployRequest{ChartPath: "/src/nv-rms/helm", ImageRepository: "registry.example/rms", ImageTag: "v1.2.3", Insecure: true}
}

const validManifest = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: rms-api-server
  namespace: rack-manager
spec:
  replicas: 1
  template:
    spec:
      containers:
        - name: rms-api-server
          image: registry.example/rms:v1.2.3
---
apiVersion: v1
kind: Service
metadata:
  name: rms-api-server
  namespace: rack-manager
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: rms-api-config
  namespace: rack-manager
data:
  config.toml: "port = 8801"
`

func TestDeployRerunRetainsOwnershipAndDoesNotRepeatLifecyclePatch(t *testing.T) {
	f := newFake()
	c := Client{Kube: f}
	for range 2 {
		result, err := c.Deploy(context.Background(), labRequest())
		if err != nil {
			t.Fatal(err)
		}
		if result.Validation != "deployment-rollout-and-tcp" || result.Endpoint != "http://rms-api-server.rack-manager.svc.cluster.local:8801" {
			t.Fatalf("unexpected result: %#v", result)
		}
	}
	if f.patches != 1 {
		t.Fatalf("lifecycle policy patched %d times", f.patches)
	}
	deployment := f.objects[key("rack-manager", "deployment", "rms-api-server")]
	if field(deployment, "spec", "strategy", "type") != "Recreate" || fmt.Sprint(field(deployment, "spec", "template", "spec", "terminationGracePeriodSeconds")) != "330" {
		t.Fatal("missing single-process shutdown policy")
	}
}

func TestDeployRejectsUnownedReleaseBeforeMutation(t *testing.T) {
	f := newFake()
	f.release = true
	_, err := (Client{Kube: f}).Deploy(context.Background(), labRequest())
	if err == nil || !strings.Contains(err.Error(), "refusing to adopt") || f.mutations != 0 {
		t.Fatalf("err=%v mutations=%d", err, f.mutations)
	}
}

func TestDeployRejectsForeignMarkerAndDeployment(t *testing.T) {
	for _, kind := range []string{"marker", "deployment", "orphan"} {
		t.Run(kind, func(t *testing.T) {
			f := ownedFake()
			switch kind {
			case "marker":
				f.objects[key("rack-manager", "configmap", markerName("rack-manager"))]["data"] = map[string]any{"release": "foreign"}
			case "deployment":
				f.objects[key("rack-manager", "deployment", "rms-api-server")]["metadata"] = map[string]any{}
			case "orphan":
				f.release = false
			}
			if _, err := (Client{Kube: f}).Deploy(context.Background(), labRequest()); err == nil || f.mutations != 0 {
				t.Fatalf("expected ownership rejection: %v", err)
			}
		})
	}
}

func TestDeployRejectsUnsafeChartBeforeMutation(t *testing.T) {
	for _, manifest := range []string{
		strings.ReplaceAll(validManifest, "namespace: rack-manager", "namespace: shared"),
		validManifest + "---\nkind: Job\nmetadata:\n  name: drop-database\n  namespace: rack-manager\n  annotations:\n    helm.sh/hook: pre-delete\n",
		strings.ReplaceAll(validManifest, "replicas: 1", "replicas: 2"),
		strings.ReplaceAll(validManifest, "registry.example/rms:v1.2.3", "foreign/image:latest"),
		"secret: [\nplaintext-password: sensitive-value\n",
	} {
		f := newFake()
		f.manifest = manifest
		_, err := (Client{Kube: f}).Deploy(context.Background(), labRequest())
		if err == nil || f.mutations != 0 || strings.Contains(err.Error(), "sensitive-value") {
			t.Fatalf("unsafe render accepted/leaked: %v", err)
		}
	}
}

func TestInstallFailureRetainsMarkerForRetry(t *testing.T) {
	f := newFake()
	f.failInstall = true
	_, err := (Client{Kube: f}).Deploy(context.Background(), labRequest())
	if err == nil || !strings.Contains(err.Error(), "RMS pod status") {
		t.Fatalf("missing actionable failure: %v", err)
	}
	if f.objects[key("rack-manager", "configmap", markerName("rack-manager"))] == nil {
		t.Fatal("lost ownership after install failure")
	}
	f.failInstall = false
	if _, err = (Client{Kube: f}).Deploy(context.Background(), labRequest()); err != nil {
		t.Fatal(err)
	}
}

func TestUninstallSuppressesHooksAndPreservesOtherResources(t *testing.T) {
	f := ownedFake()
	f.objects[key("rack-manager", "persistentvolumeclaim", "firmware")] = map[string]any{"kind": "PersistentVolumeClaim"}
	req := DestroyRequest{Confirm: true}
	result, err := (Client{Kube: f}).Destroy(context.Background(), req)
	if err != nil || !result.Removed || !result.DataRetained {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	found := false
	for _, args := range f.commands {
		if args[0] == "uninstall" {
			found = strings.Contains(strings.Join(args, " "), "--no-hooks")
		}
	}
	if !found || f.objects[key("rack-manager", "persistentvolumeclaim", "firmware")] == nil {
		t.Fatal("uninstall must suppress hooks and preserve data")
	}
	result, err = (Client{Kube: f}).Destroy(context.Background(), req)
	if err != nil || result.Removed {
		t.Fatalf("repeat cleanup not idempotent: %+v %v", result, err)
	}
}

func TestUninstallBlocksLiveNICoUntilDetached(t *testing.T) {
	f := ownedFake()
	f.objects[key("nico-system", "deployment", "nico-api")] = map[string]any{"spec": map[string]any{"replicas": 1}}
	_, err := (Client{Kube: f}).Destroy(context.Background(), DestroyRequest{Confirm: true})
	if err == nil || f.mutations != 0 {
		t.Fatal("removed RMS with active NICo callers")
	}
	if _, err = (Client{Kube: f}).Destroy(context.Background(), DestroyRequest{Confirm: true, ClientsDetached: true}); err != nil {
		t.Fatal(err)
	}
}

func TestValidationAndDryRunRequireNoCluster(t *testing.T) {
	for _, edit := range []func(*DeployRequest){
		func(r *DeployRequest) { r.ImageTag = "latest" }, func(r *DeployRequest) { r.ImageTag = "main" }, func(r *DeployRequest) { r.ChartPath = "relative" },
		func(r *DeployRequest) { r.Insecure = false }, func(r *DeployRequest) { r.DatabaseMode = "external" },
		func(r *DeployRequest) { r.DatabaseMode = "standalone" }, func(r *DeployRequest) { r.ImageRepository = "repo:tag" },
	} {
		req := labRequest()
		edit(&req)
		if _, err := (Client{DryRun: true}).Deploy(context.Background(), req); err == nil {
			t.Fatalf("accepted invalid request: %+v", req)
		}
	}
	if _, err := (Client{DryRun: true}).Deploy(context.Background(), labRequest()); err != nil {
		t.Fatal(err)
	}
	if _, err := (Client{DryRun: true}).Destroy(context.Background(), DestroyRequest{}); err == nil {
		t.Fatal("destroy missing confirmation accepted")
	}
	if _, err := (Client{DryRun: true}).Destroy(context.Background(), DestroyRequest{Confirm: true}); err != nil {
		t.Fatal(err)
	}
}

func TestOverridesDisableDestructiveAndOptionalDependencies(t *testing.T) {
	req, _ := normalizeDeploy(labRequest())
	raw, err := values(req)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err = yaml.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, keys := range [][]string{{"dropDatabaseOnUninstall"}, {"apiServer", "serviceMonitor", "enabled"}, {"certificates", "enabled"}, {"postgres", "enabled"}, {"rmsPostgres", "patchExternalCluster", "enabled"}} {
		if field(decoded, keys...) != false {
			t.Fatalf("missing false override for %v", keys)
		}
	}
}

// TestAuthoritativeChartRendering exercises the real chart without creating any
// cluster resources. The chart is supplied by the caller, never copied here.
func TestAuthoritativeChartRendering(t *testing.T) {
	chart := os.Getenv("RMS_TEST_CHART_PATH")
	if chart == "" {
		t.Skip("set RMS_TEST_CHART_PATH to an nv-rms Helm chart checkout")
	}
	if _, err := osexec.LookPath("helm"); err != nil {
		t.Skip("Helm is unavailable")
	}
	for _, profile := range []struct {
		name, mode, site string
		insecure         bool
		wantErr          bool
	}{
		{name: "memory-lab", mode: "memory", insecure: true},
		{name: "secure-memory", mode: "memory", site: "apiServer:\n  tls:\n    existingSecret: rms-api-tls\n  defaultSwitchDomain: lab.example\n  clientTlsCertificates:\n    - domain: lab.example\n      secret: rms-switch-client\n"},
		{name: "secure-external", mode: "external", site: "apiServer:\n  tls:\n    existingSecret: rms-api-tls\n  defaultSwitchDomain: lab.example\n  clientTlsCertificates:\n    - domain: lab.example\n      secret: rms-switch-client\ndatabase:\n  host: postgres.lab.svc.cluster.local\n  name: rms_lab\n  credentialsSecret: rms-database-credentials\n"},
		{name: "external-placeholders", mode: "external", insecure: true, site: "{}\n", wantErr: true},
	} {
		t.Run(profile.name, func(t *testing.T) {
			req := labRequest()
			req.ChartPath, req.DatabaseMode, req.Insecure = chart, profile.mode, profile.insecure
			if profile.site != "" {
				req.ValuesPath = filepath.Join(t.TempDir(), "site-values.yaml")
				if err := os.WriteFile(req.ValuesPath, []byte(profile.site), 0600); err != nil {
					t.Fatal(err)
				}
			}
			req, err := normalizeDeploy(req)
			if err != nil {
				t.Fatal(err)
			}
			overrides, err := values(req)
			if err != nil {
				t.Fatal(err)
			}
			args := append([]string{"template", req.Release, req.ChartPath}, chartArgs(req)...)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			command := osexec.CommandContext(ctx, "helm", args...)
			command.Stdin = strings.NewReader(string(overrides))
			out, err := command.Output()
			if err != nil {
				t.Fatalf("render authoritative chart: %v", err)
			}
			err = validateManifest(out, req)
			if (err != nil) != profile.wantErr {
				t.Fatalf("manifest validation error=%v, wantErr=%v", err, profile.wantErr)
			}
		})
	}
}
