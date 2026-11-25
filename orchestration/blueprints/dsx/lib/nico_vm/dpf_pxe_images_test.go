// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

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
	for _, name := range []string{"library/nico/lab/build-pxe-artifacts.sh"} {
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
	for _, name := range []string{"library/nico/lab/build-pxe-artifacts.sh", "dante/pxe-builder-source.sh"} {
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

func TestDPFPXEStagingTransportIsScopedAndFailsClosed(t *testing.T) {
	const registry = "192.0.2.10:5000"
	for _, tc := range []struct {
		name, operation, registry, image, platform, failure string
		staging, wantFailure                                bool
	}{
		{name: "staging-arm64", operation: "pull", registry: registry, image: registry + "/nico/static:1", platform: "linux/arm64", staging: true},
		{name: "staging-amd64", operation: "pull", registry: registry, image: registry + "/other/static:1", platform: "linux/amd64", staging: true},
		{name: "ipv6-staging", operation: "pull", registry: "[::1]:5000", image: "[::1]:5000/nico/static:1", platform: "linux/arm64", staging: true},
		{name: "port-lookalike", operation: "pull", registry: registry, image: registry + "0/nico/static:1", platform: "linux/arm64"},
		{name: "host-lookalike", operation: "pull", registry: "registry.example", image: "registry.example.evil/nico/static:1", platform: "linux/arm64"},
		{name: "private-cache", operation: "pull", registry: registry, image: "nvcr.io/other/team/custom-static:override", platform: "linux/arm64"},
		{name: "registry-unset", operation: "pull", image: registry + "/nico/static:1", platform: "linux/arm64"},
		{name: "staging-pull-denied", operation: "pull", registry: registry, image: registry + "/nico/static:1", platform: "linux/arm64", staging: true, failure: "transfer", wantFailure: true},
		{name: "cache-pull-denied", operation: "pull", registry: registry, image: "nvcr.io/other/team/custom-static:override", platform: "linux/arm64", failure: "transfer", wantFailure: true},
		{name: "wrong-platform", operation: "pull", registry: registry, image: registry + "/nico/static:1", platform: "linux/arm64", staging: true, failure: "platform", wantFailure: true},
		{name: "inspect-failure", operation: "pull", registry: registry, image: registry + "/nico/static:1", platform: "linux/arm64", staging: true, failure: "inspect", wantFailure: true},
		{name: "staging-push", operation: "push", registry: registry, image: registry + "/nico/static:1", staging: true},
		{name: "push-lookalike", operation: "push", registry: registry, image: registry + "0/nico/static:1"},
		{name: "private-push", operation: "push", registry: registry, image: "nvcr.io/other/team/custom-static:override"},
		{name: "push-unset", operation: "push", image: registry + "/nico/static:1"},
		{name: "staging-push-denied", operation: "push", registry: registry, image: registry + "/nico/static:1", staging: true, failure: "transfer", wantFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			log := filepath.Join(bin, "commands")
			fake := `#!/bin/bash
set -eu
tool=${0##*/}
printf '%s %s\n' "$tool" "$*" >>"$DPF_PXE_TEST_LOG"
if [[ $tool == skopeo || $1 == pull || $1 == push ]]; then
  [[ $DPF_PXE_TEST_FAILURE != transfer ]] || { echo 'unauthorized: access denied' >&2; exit 42; }
elif [[ $1 == image && $2 == inspect ]]; then
  [[ $DPF_PXE_TEST_FAILURE != inspect ]] || exit 43
  if [[ $DPF_PXE_TEST_FAILURE == platform ]]; then echo linux/386; else echo "$DPF_PXE_TEST_PLATFORM"; fi
else
  exit 99
fi
`
			for _, name := range []string{"docker", "skopeo"} {
				if err := os.WriteFile(filepath.Join(bin, name), []byte(fake), 0755); err != nil {
					t.Fatal(err)
				}
			}
			script := "source assets/adapter/pxe-cache.sh\n"
			if tc.operation == "pull" {
				script += `dante_dpf_pull_platform_image "$DPF_PXE_TEST_IMAGE" "$DPF_PXE_TEST_PLATFORM"`
			} else {
				script += `dante_dpf_push_image "$DPF_PXE_TEST_IMAGE"`
			}
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "DANTE_DPF_REGISTRY="+tc.registry,
				"DPF_PXE_TEST_LOG="+log, "DPF_PXE_TEST_IMAGE="+tc.image, "DPF_PXE_TEST_PLATFORM="+tc.platform, "DPF_PXE_TEST_FAILURE="+tc.failure)
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.wantFailure {
				t.Fatalf("unexpected result: %v %s", err, out)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			want := "docker " + tc.operation + " " + tc.image
			if tc.operation == "pull" {
				want = "docker pull --platform " + tc.platform + " " + tc.image
			}
			if tc.staging {
				want = "skopeo copy --dest-no-creds --dest-tls-verify=false docker-daemon:" + tc.image + " docker://" + tc.image
				if tc.operation == "pull" {
					platform := strings.Split(tc.platform, "/")
					want = "skopeo --override-os " + platform[0] + " --override-arch " + platform[1] + " copy --src-no-creds --src-tls-verify=false docker://" + tc.image + " docker-daemon:" + tc.image
				}
			}
			if lines[0] != want {
				t.Fatalf("incorrect transport or authentication boundary: %q, expected %q", lines[0], want)
			}
			wantCalls := 1
			if tc.operation == "pull" && tc.failure != "transfer" {
				wantCalls++
				if lines[len(lines)-1] != "docker image inspect --format {{.Os}}/{{.Architecture}} "+tc.image {
					t.Fatalf("missing platform validation: %s", data)
				}
			}
			if len(lines) != wantCalls {
				t.Fatalf("unexpected fallback or command after failure: %s", data)
			}
		})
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
	_, err := DPFBuildPXEImages(DPFBuildPXEImagesRequest{WorkingDirectory: "/tmp/dante/nico-pxe", Registry: "localhost:5000/nico"})
	if err == nil || !strings.Contains(err.Error(), "scout_binary_path") {
		t.Fatalf("missing static prerequisites accepted: %v", err)
	}
}
