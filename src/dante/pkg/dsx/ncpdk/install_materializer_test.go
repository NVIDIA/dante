// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The install runs under umask 077, so the NCPDK checkout is owner-only. The materializer image's Dockerfile COPYs
// its entrypoint with the file's modes and runs as its own user, which then could not run it ("Permission denied").
// build_materializer must hand Docker a tree that others can read, and the catalog tag must name the recipe, so an
// image built by the old recipe is not pulled again.
func TestBuildMaterializerContextIsReadableByTheImageUser(t *testing.T) {
	for _, tool := range []string{"bash", "stat"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	start := strings.Index(installScript, "build_materializer() {")
	end := strings.Index(installScript[start:], "\n}\n")
	if start < 0 || end < 0 {
		t.Fatal("build_materializer not found")
	}
	function := installScript[start : start+end+3]
	if !strings.Contains(installScript, "materializer_recipe=r2") ||
		!strings.Contains(installScript, `-$materializer_recipe-$arch")`) {
		t.Error("the materializer tag does not name the recipe")
	}

	d := t.TempDir()
	docker := filepath.Join(d, "ncpdk", "dsx-sbom", "argocd", "docker")
	if err := os.MkdirAll(docker, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docker, "entrypoint.sh"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docker, "Dockerfile"), []byte("FROM scratch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	modes := filepath.Join(d, "modes")
	script := "set -euo pipefail\numask 077\nD=$1 materializer_image=m:t\n" +
		"die() { echo \"die: $*\" >&2; exit 1; }\n" +
		"docker() { :; }\n" + function +
		// dk records the modes Docker would see at build time, and writes an archive on save.
		"dk() { case $1 in build) stat -c '%a %n' \"$D\"/ncpdk/dsx-sbom/argocd/docker/* \"$D\"/ncpdk/dsx-sbom/argocd >\"$MODES\" ;; save) echo archive ;; esac; }\n" +
		"build_materializer \"$D/out.tar\"\n"
	cmd := exec.Command("bash", "-c", script, "bash", d)
	cmd.Env = append(os.Environ(), "MODES="+modes)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got, err := os.ReadFile(modes)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"755 " + filepath.Join(docker, "entrypoint.sh"), "644 " + filepath.Join(docker, "Dockerfile"),
		"755 " + filepath.Join(d, "ncpdk", "dsx-sbom", "argocd")} {
		if !strings.Contains(string(got), want+"\n") {
			t.Errorf("the build context has %q, want %q", got, want)
		}
	}
}
