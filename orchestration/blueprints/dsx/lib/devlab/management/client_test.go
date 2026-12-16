// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package management

import (
	dexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagementKernelPreflight(t *testing.T) {
	for _, action := range []string{"bootstrap", "preflight", "prepare", "verify", "inspect", "retain", "delete"} {
		want := action == "bootstrap" || action == "preflight" || action == "prepare"
		if strings.HasPrefix(lifecycleCommand(action, nil), checkKubeletSysctls) != want {
			t.Fatalf("incorrect kernel precheck selection for %s", action)
		}
	}
	dir := t.TempDir()
	// The fake accepts reads only. A missing setting exercises the error path.
	fake := `#!/bin/sh
[ "$#" = 2 ] && [ "$1" = "-n" ] || exit 2
case "$2" in
vm.overcommit_memory) echo 1 ;;
kernel.panic) echo "${REBOOT_TIMEOUT:-10}" ;;
kernel.panic_on_oops) [ -z "$MISSING_OOPS" ] || exit 1; echo 1 ;;
*) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "sysctl"), []byte(fake), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MISSING_OOPS", "")
	t.Setenv("REBOOT_TIMEOUT", "10")
	if out, err := exec.Command("sh", "-c", checkKubeletSysctls).CombinedOutput(); err != nil {
		t.Fatalf("matching host rejected: %s: %v", out, err)
	}
	t.Setenv("MISSING_OOPS", "1")
	t.Setenv("REBOOT_TIMEOUT", "0")
	out, err := exec.Command("sh", "-c", checkKubeletSysctls).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "kernel.panic=0 (expected 10)") ||
		!strings.Contains(string(out), "kernel.panic_on_oops=unreadable (expected 1)") {
		t.Fatalf("unexpected precheck result: %s: %v", out, err)
	}
}

func TestManagedSelection(t *testing.T) {
	cfg := Config{DeploymentID: "54dd1abe-2953-4285-a18a-469b712a17af", Image: strings.Repeat("a", 64), Pool: "default"}
	if err := cfg.Validate("/home/test/.kube/config"); err == nil {
		t.Fatal("accepted different remote target")
	}
	if Environment("/home/test/.kube/config") != "" {
		t.Fatal("changed legacy environment")
	}
	if e := Environment(cfg.Path()); !strings.Contains(e, cfg.Path()) || !strings.Contains(e, cfg.DeploymentID+"/bin") {
		t.Fatal(e)
	}
	previous := dexec.DefaultExecMode
	dexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dexec.DefaultExecMode = previous })
	for _, action := range []string{"bootstrap", "preflight", "prepare", "publish", "inspect", "verify", "retain", "delete"} {
		r, err := Run(nil, cfg, action)
		if err != nil || r.RemoteConfig != cfg.Path() || r.Instance != Instance {
			t.Fatalf("%s: %v %v", action, r, err)
		}
	}
}

func TestSelectionWithSSHDiagnostics(t *testing.T) {
	var selected Selection
	output := []byte("warning before\nDSX_MANAGEMENT_RESULT={\"instance\":\"dsx-management\"}\nwarning after\n")
	if err := decodeSelection(output, &selected); err != nil || selected.Instance != Instance {
		t.Fatalf("decodeSelection() = %v, %v", selected, err)
	}
}
