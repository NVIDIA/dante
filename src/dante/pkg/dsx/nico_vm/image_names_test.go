// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func TestSupportImageInventoryUsesBuildNames(t *testing.T) {
	want := map[string]string{
		"nico-vm-arm64-builder": "build-artifacts-container-cross-aarch64", "nico-vm-arm64-binaries": "arm64-binaries",
		"nico-vm-bmc-mock": "bmc-mock", "nico-vm-forge-dpu-agent": "forge-dpu-agent", "nico-vm-forge-dhcp-server": "forge-dhcp-server",
		"nico-vm-otelcol-contrib": "otelcol-contrib", "nico-vm-hbn-shim": "doca_hbn", "nico-vm-router": "nico-local-router",
		"nico-vm-socks": "nico-local-socks", "nico-vm-pxe-builder": "nico-local-pxe-builder", "nico-vm-pxe-artifacts": "nico-local-pxe-artifacts",
	}
	for _, arch := range []string{"arm64", "amd64"} {
		images, err := SupportImageInventory(BuildSupportImagesRequest{Architecture: arch, Tag: "source", IncludePXE: true, ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(images) != len(want) {
			t.Fatalf("unexpected support inventory: %d", len(images))
		}
		for _, image := range images {
			if image.Path != want[image.Key] {
				t.Fatalf("wrong build name: %+v", image)
			}
			if image.Key == "nico-vm-pxe-builder" && image.Reference != "nvcr.io/org/team/nico-local-pxe-builder:nico-local-"+arch+"-trixie-v1" {
				t.Fatalf("PXE compiler lost source recipe tag: %+v", image)
			}
		}
	}
}

func TestVMBuilderCacheUsesRemoteArchitectureRecipeTag(t *testing.T) {
	script, err := renderImageCacheScript(cachetypes.Config{Repository: "nvcr.io/org/team"}, "source")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"arm64", "amd64"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "uname"), []byte("#!/bin/sh\nprintf '%s\\n' "+arch+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", "-c", script+"\ndante_vm_cache_reference nico-vm-pxe-builder\n")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		output, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(output)) != "nvcr.io/org/team/nico-local-pxe-builder:nico-local-"+arch+"-trixie-v1" {
			t.Fatalf("wrong native builder reference for %s: %v %s", arch, err, output)
		}
	}
}
