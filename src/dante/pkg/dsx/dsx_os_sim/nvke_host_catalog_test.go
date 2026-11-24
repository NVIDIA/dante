// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// nvke-host-catalog.sh writes where dsx-site.sh's nvke_get looks: the same catalog path under work_dir.
func TestNVKEHostCatalogSharesTheCatalog(t *testing.T) {
	host, err := assets.ReadFile("assets/nvke-host-catalog.sh")
	if err != nil {
		t.Fatal(err)
	}
	site, err := assets.ReadFile("assets/dsx-site.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`readonly TYPE_NAME=dsx-site`, `readonly WORK_DIR=${DSX_SITE_WORK_DIR:-/var/lib/dsx-site}`} {
		if !strings.Contains(string(host), part) || !strings.Contains(string(site), part) {
			t.Errorf("both scripts must define %q", part)
		}
	}
	if !strings.Contains(string(host), `readonly CATALOG="$WORK_DIR/$TYPE_NAME/catalog"`) ||
		!strings.Contains(string(site), `readonly ROOT="$WORK_DIR/$TYPE_NAME"`) ||
		!strings.Contains(string(site), `readonly CATALOG="$ROOT/catalog"`) {
		t.Error("the host script's catalog is not dsx-site.sh's")
	}
	if !strings.Contains(string(host), "for component in node nvkectl controller capiProvisioned; do\n    nvke_get \"$component\" \"$CATALOG\"") {
		t.Error("the host script does not get every NVKE component into the catalog")
	}
}

// The tool check: podman 4 and an awk with interval expressions pass; podman 3 (the 22.04 container's) fails with
// the cause, after one apt-get install attempt.
func TestNVKEHostCatalogTools(t *testing.T) {
	requireTools(t, "bash")
	dir := stagedAssets(t)
	run := func(podman, awk string) (string, error) {
		bin := t.TempDir()
		write := func(name, body string) {
			if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		write("podman", "echo "+podman)
		write("awk", awk)
		write("apt-get", `echo "apt-get $*" >&2; exit 1`)
		cmd := exec.Command("bash", "-c", `source "$1"; nvke_host_tools && echo TOOLS-OK`, "bash",
			filepath.Join(dir, "nvke-host-catalog.sh"))
		cmd.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if _, err := exec.LookPath("gawk"); err != nil {
		t.Skip("gawk is unavailable")
	}
	gnu := `exec gawk "$@"`
	if out, err := run("4.9.3", gnu); err != nil || !strings.Contains(out, "TOOLS-OK") || strings.Contains(out, "apt-get") {
		t.Fatalf("podman 4 + GNU awk: %v %s", err, out)
	}
	out, err := run("3.4.4", gnu)
	if err == nil || !strings.Contains(out, "apt-get install") || !strings.Contains(out, "podman") ||
		!strings.Contains(out, "need podman 4 or later on the host (found 3.4.4)") {
		t.Fatalf("podman 3: want failure naming podman 4, got %v %s", err, out)
	}
	out, err = run("4.9.3", "exit 1")
	if err == nil || !strings.Contains(out, "gawk") || !strings.Contains(out, "interval expressions") {
		t.Fatalf("mawk-like awk: want failure naming GNU awk, got %v %s", err, out)
	}
}
