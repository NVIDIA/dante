// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_vm

import (
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVMBundleDryRunDoesNotConnectOrRestore(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = old })
	working := filepath.Join(t.TempDir(), "missing")
	err := NewClient(nil).RestoreVMBundle(vmtypes.BundleConfig{Reference: "nvcr.io/0494871591892252/devtech-core/nico-vm-bundle:v1"}, working, "/assets", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(working); !os.IsNotExist(err) {
		t.Fatalf("dry run touched workspace: %v", err)
	}
}

func TestVMBundleReferences(t *testing.T) {
	plainHTTP := true
	if err := ValidateVMBundle(vmtypes.BundleConfig{Reference: "registry.test/bundle:v1", PlainHTTP: &plainHTTP}, false); err == nil {
		t.Fatal("accepted unsupported remote HTTP VM registry")
	}
	if err := ValidateVMBundle(vmtypes.BundleConfig{Reference: "127.0.0.1:5000/test/bundle:v1", PlainHTTP: &plainHTTP}, false); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"registry.test/bundle", "https://registry.test/bundle:v1", "registry.test/bundle:tag;echo", "registry.test/bundle@sha256:abc"} {
		if err := ValidateVMBundle(vmtypes.BundleConfig{Reference: ref}, false); err == nil {
			t.Fatalf("accepted %q", ref)
		}
	}
	ref := "localhost:5000/test/bundle@sha256:" + strings.Repeat("a", 64)
	if err := ValidateVMBundle(vmtypes.BundleConfig{Reference: ref}, false); err != nil {
		t.Fatal(err)
	}
	if err := ValidateVMBundle(vmtypes.BundleConfig{Reference: ref}, true); err == nil {
		t.Fatal("accepted digest publication")
	}
}

func TestVMBundleArtifactBoundary(t *testing.T) {
	archive, _, err := DPFArchive()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "snapshot.tar.gz")
	if err := os.WriteFile(file, archive, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", "dpf_test_assets/vm_bundle_test.py", "assets/adapter/vm_bundle.py", file)
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bundle tests: %v\n%s", err, output)
	}
}
