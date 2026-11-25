// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build linux

package dsx_os_sim

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The credentials stage writes owner-only files, but later stages run as the same process and must create files that
// the operator can read (the InfraSim source that root clones and the operator builds). The stage must restore the
// caller's umask.
func TestCredentialsStageRestoresUmask(t *testing.T) {
	h := newDestroyHarness(t, "exit 0\n")
	// The harness user cannot hand files to another user: drop the owner and group options.
	h.write(filepath.Join(h.stubs, "install"), "#!/bin/bash\nargs=()\nwhile (($#)); do\n"+
		"  case $1 in -o|-g) shift 2 ;; *) args+=(\"$1\"); shift ;; esac\ndone\nexec /usr/bin/install \"${args[@]}\"\n")
	h.write(filepath.Join(h.stubs, "chown"), "#!/bin/sh\nexit 0\n")
	h.write(filepath.Join(h.root, "inputs/redfish-password"), strings.Repeat("a1", 32)+"\n")

	script, err := os.ReadFile(filepath.Join(h.root, "assets/dsx-site.sh"))
	if err != nil {
		t.Fatal(err)
	}
	// The functions without the final `main "$@"` call.
	body := strings.TrimSuffix(strings.TrimRight(string(script), "\n"), `main "$@"`)
	if body == strings.TrimRight(string(script), "\n") {
		t.Fatal(`dsx-site.sh no longer ends with main "$@"`)
	}
	library := filepath.Join(h.root, "assets/dsx-site-functions.sh")
	h.write(library, body)

	command := exec.Command("bash", "-c", `set -euo pipefail; umask 022; source "$1"; stage_credentials; umask`, "test", library)
	command.Env = []string{
		"PATH=" + h.stubs + ":" + os.Getenv("PATH"),
		"DSX_SITE_WORK_DIR=" + filepath.Join(h.root, "work"), "DSX_SITE_INPUTS_DIR=" + filepath.Join(h.root, "inputs"),
		"DSX_SITE_ASSETS_DIR=" + filepath.Join(h.root, "assets"), "DSX_SITE_ASSETS_SHA256=abc",
		"DSX_SITE_OPERATOR=operator",
	}
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("stage_credentials: %v\n%s", err, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if got := lines[len(lines)-1]; got != "0022" {
		t.Fatalf("umask after stage_credentials = %s, want the caller's 0022", got)
	}
	for _, name := range []string{"redfish-password", "redfish.curl"} {
		info, err := os.Stat(filepath.Join(h.root, "work/dsx-site/secrets", name))
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("%s has mode %o, want 600", name, mode)
		}
	}
}
