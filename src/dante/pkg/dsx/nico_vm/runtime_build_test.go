// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_vm

import (
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestBuildVMRuntimeDryRunDoesNotCreateWorkspace(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	directory := filepath.Join(t.TempDir(), "missing")
	result, err := BuildVMRuntime(vmtypes.RuntimeBuildConfig{WorkingDirectory: directory, ImageRegistry: cachetypes.Config{Repository: "nvcr.io/example/team"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete {
		t.Fatal("dry-run reported a completed build")
	}
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatalf("dry-run created workspace: %v", err)
	}
}
func TestRuntimeArtifactBoundary(t *testing.T) {
	cmd := exec.Command("python3", "dpf_test_assets/runtime_artifacts_test.py", "assets/adapter")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("runtime artifact tests: %v\n%s", err, output)
	}
}

func TestRuntimePublicationClosure(t *testing.T) {
	cmd := exec.Command("python3", "dpf_test_assets/runtime_publication_test.py", "assets/adapter")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("runtime publication tests: %v\n%s", err, output)
	}
}
