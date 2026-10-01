// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_dpf

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func pxeSourceFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"library/nico/lab/build-pxe-artifacts.sh", "library/nico/lab/publish-dpu-image.sh"} {
		data, err := os.ReadFile(filepath.Join("assets/reference", name))
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, data, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "dante"), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", "assets/adapter/configure-pxe-cache.py", "wire", root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("wire pinned source: %v %s", err, out)
	}
	return root
}

func TestDPFPXECacheWiringPreservesRecipesAndFailsClosed(t *testing.T) {
	root := pxeSourceFixture(t)
	for _, name := range []string{"library/nico/lab/build-pxe-artifacts.sh", "library/nico/lab/publish-dpu-image.sh", "dante/pxe-builder-source.sh"} {
		if out, err := exec.Command("bash", "-n", filepath.Join(root, name)).CombinedOutput(); err != nil {
			t.Fatalf("syntax %s: %v %s", name, err, out)
		}
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "commands")
	fake := `#!/bin/sh
echo "$*" >>"$DPF_PXE_TEST_LOG"
if [ "$1" = image ] && [ "$2" = inspect ]; then
 case $(uname -m) in arm64|aarch64) echo linux/arm64 ;; *) echo linux/amd64 ;; esac
fi
if [ "$1" = start ]; then exit 42; fi
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fake), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", "source assets/adapter/pxe-cache.sh\ndante_dpf_prepare_pxe_builder test-builder ubuntu:26.04\n")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "DANTE_DPF_SOURCE="+root, "DPF_PXE_TEST_LOG="+log, "DANTE_DPF_PXE_BUILDER_CACHE_IMAGE=")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("source installation failure ignored: %s", out)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "commit ") || strings.Contains(string(data), "push ") {
		t.Fatalf("failed builder was committed or published: %s", data)
	}
}

func TestDPFPXEFinalDigestTracksInputsIndependentlyOfPaths(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "dante"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dante-source-manifest.json"), []byte("pinned source"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(directory, content, base string) string {
		file := filepath.Join(directory, "input.vmi")
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("python3", "assets/adapter/pxe-input-digest.py", "final", base, "true", file)
		cmd.Env = append(os.Environ(), "DANTE_DPF_SOURCE="+root)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("digest: %v %s", err, out)
		}
		return string(out)
	}
	a := run(t.TempDir(), "same disk", "sha256:base")
	if a != run(t.TempDir(), "same disk", "sha256:base") {
		t.Fatal("workspace path changed cache key")
	}
	if a == run(t.TempDir(), "different disk", "sha256:base") {
		t.Fatal("different DPU image reused a cache key")
	}
	if a == run(t.TempDir(), "same disk", "sha256:different-base") {
		t.Fatal("different static base reused a cache key")
	}
}

func TestDPFPXERequiresStaticInputsBeforeAnyBuild(t *testing.T) {
	_, err := BuildPXEImages(BuildPXEImagesRequest{WorkingDirectory: "/tmp/dante/nico-pxe", Registry: "localhost:5000/nico"})
	if err == nil || !strings.Contains(err.Error(), "scout_binary_path") {
		t.Fatalf("missing static prerequisites accepted: %v", err)
	}
}
