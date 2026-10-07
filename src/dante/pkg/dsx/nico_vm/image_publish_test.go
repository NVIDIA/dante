// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublishVMImagesUsesExplicitDestinations(t *testing.T) {
	directory := t.TempDir()
	binary := filepath.Join(directory, "vm")
	calls := filepath.Join(directory, "calls")
	t.Setenv("TEST_CALLS", calls)
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >\"$TEST_CALLS\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	req := vmtypes.ImagePublishConfig{StateDirectory: filepath.Join(directory, "state"), VMBinaryPath: binary, Images: []vmtypes.ImagePublication{{Image: "nico-local-dpf/dpu-os", Destination: "127.0.0.1:5000/nico/dpu-os:v1"}}}
	result, err := PublishVMImages(req)
	if err != nil || !result.Complete {
		t.Fatalf("%+v %v", result, err)
	}
	content, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	expected := strings.Join([]string{"--state-dir", req.StateDirectory, "image", "push", req.Images[0].Image, req.Images[0].Destination, ""}, "\n")
	if string(content) != expected {
		t.Fatalf("unexpected invocation: %s", content)
	}
}
func TestPublishVMImagesDryRun(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	_, err := PublishVMImages(vmtypes.ImagePublishConfig{StateDirectory: "/var/tmp/nonexistent-vm-state", VMBinaryPath: "/nonexistent/vm", Images: []vmtypes.ImagePublication{{Image: "disk", Destination: "127.0.0.1:5000/nico/disk:v1"}}})
	if err != nil {
		t.Fatal(err)
	}
}
