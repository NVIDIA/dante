// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_vm

import (
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteVMBuildDryRunNeverTouchesControllerFilesystem(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = old })
	dir := filepath.Join(t.TempDir(), "remote-only")
	yes := true
	req := vmtypes.ImageBuildConfig{Architecture: "arm64", WorkingDirectory: dir, SourcePath: "/remote/source", VMBinaryPath: "/remote/bin/vm", ScoutBinaryPath: "/remote/scout", Registry: "spark:5000/nico", ImageTag: "pinned", ImageRegistry: cachetypes.Config{Repository: "spark:5000/nico"}, BuildSupportImages: &yes}
	result, err := NewClient(nil).BuildVMImages(req)
	if err != nil || result.Complete {
		t.Fatalf("remote image dry-run: %+v %v", result, err)
	}
	runtime, err := NewClient(nil).BuildVMRuntime(vmtypes.RuntimeBuildConfig{WorkingDirectory: dir, ImageRegistry: req.ImageRegistry})
	if err != nil || runtime.Complete {
		t.Fatalf("remote runtime dry-run: %+v %v", runtime, err)
	}
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("controller workspace created: %v", err)
	}
}

func TestRemoteBuildMissingSSHDoesNotFallBackToLocal(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "standard"
	t.Cleanup(func() { danteexec.DefaultExecMode = old })
	err := NewClient(nil).requireARM64BuildHost()
	if err == nil || !strings.Contains(err.Error(), "SSH") {
		t.Fatalf("expected target connection failure: %v", err)
	}
}
