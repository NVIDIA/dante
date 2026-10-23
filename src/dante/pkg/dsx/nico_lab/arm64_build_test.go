// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/buildhost"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestARMOnlyBuildRejectsNonARMHost(t *testing.T) {
	_, err := buildImagesArchitecture("images-arm64", "amd64")
	assert.ErrorContains(t, err, "requires an aarch64 build host")
	for _, detected := range []string{"arm64", "remote"} {
		architecture, err := buildImagesArchitecture("images-arm64", detected)
		assert.NilError(t, err)
		assert.Equal(t, architecture, "arm64")
	}
}

func TestARMOnlyBuildDryRunPublishesOnlyARMArtifacts(t *testing.T) {
	original := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = original })
	result, err := NewClient().BuildImages(BuildImagesRequest{
		SourcePath: "/srv/nico", Registry: "registry.example/nico", Tag: "test",
		Target: "images-arm64", BuilderName: "dante-test", IncludeMachineATron: true,
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Architecture, "arm64")
	for _, image := range []string{"nico", "boot-artifacts-aarch64", "machine-validation", "machine-a-tron"} {
		assert.Assert(t, slices.Contains(result.Images, image))
	}
	for _, image := range []string{"boot-artifacts-x86_64"} {
		assert.Assert(t, !slices.Contains(result.Images, image))
	}
}

func TestARMOnlyBuildCommands(t *testing.T) {
	for _, tc := range []struct {
		name     string
		makefile string
		failure  string
	}{
		{"arm-only-targets-and-platforms", "NICO_ARCHES ?= amd64 arm64\nDPU_ARCHES ?= amd64 arm64\nimages-machine-validation-arm:\nimages-bfb-arm:\n", ""},
		{"reject-legacy-makefile", "", "supporting NICO_ARCHES"},
		{"reject-missing-validation-target", "NICO_ARCHES ?= arm64\nDPU_ARCHES ?= arm64\n", "target images-machine-validation-arm"},
		{"reject-missing-bfb-target", "NICO_ARCHES ?= arm64\nDPU_ARCHES ?= arm64\nimages-machine-validation-arm:\n", "target images-bfb-arm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			bin := t.TempDir()
			log := filepath.Join(t.TempDir(), "commands")
			makefile := tc.makefile + "images:\n\t@true\n"
			assert.NilError(t, os.WriteFile(filepath.Join(root, "Makefile"), []byte(makefile), 0o600))
			assert.NilError(t, os.MkdirAll(filepath.Join(root, "crates/machine-a-tron"), 0o700))
			recipe, err := os.ReadFile("../../../../../ci/dsx-publication/tests/fixtures/cargo-cache/Dockerfile.machine-a-tron")
			assert.NilError(t, err)
			assert.NilError(t, os.WriteFile(filepath.Join(root, "crates/machine-a-tron/Dockerfile"), recipe, 0o600))
			for _, tool := range []string{"docker", "make"} {
				assert.NilError(t, os.WriteFile(filepath.Join(bin, tool), []byte("#!/bin/sh\nprintf '%s %s\\n' \"${0##*/}\" \"$*\" >>\"$BUILD_TEST_LOG\"\n"), 0o700))
			}
			req := BuildImagesRequest{BuildCache: buildhost.Config{Root: t.TempDir()}, Target: "images-arm64", Registry: "registry.example/nico", Tag: "test", IncludeMachineATron: true}
			script := renderBuildImagesCommands(req, root, "dante-test", "registry.example", "arm64", buildImagesMakeArgs(req, "arm64"))
			command := exec.Command("bash", "-c", script)
			command.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "BUILD_TEST_LOG="+log)
			output, err := command.CombinedOutput()
			if tc.failure != "" {
				assert.Assert(t, err != nil)
				assert.Assert(t, strings.Contains(string(output), tc.failure))
				_, err = os.Stat(log)
				assert.Assert(t, os.IsNotExist(err), "unsupported checkout must fail before any build")
				return
			}
			assert.NilError(t, err, string(output))
			commands, err := os.ReadFile(log)
			assert.NilError(t, err)
			for _, required := range []string{"make images images-machine-validation-arm images-bfb-arm", "NICO_ARCHES=arm64", "DPU_ARCHES=arm64", "--platform linux/arm64"} {
				assert.Assert(t, strings.Contains(string(commands), required), string(commands))
			}
			for _, forbidden := range []string{"images-all", "images-machine-validation ", "images-bfb ", "images-boot-artifacts", "linux/amd64", "boot-artifacts-x86_64"} {
				assert.Assert(t, !strings.Contains(string(commands), forbidden), string(commands))
			}
		})
	}
}

func TestDPFBuildDryRunReportsModeledFirmwareSeparately(t *testing.T) {
	original := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = original })
	for _, target := range []string{"images", "images-arm64", "images-all"} {
		t.Run(target, func(t *testing.T) {
			result, err := NewClient().BuildImages(BuildImagesRequest{
				SourcePath: "/srv/nico", Registry: "registry.example/nico", Tag: "test",
				Target: target, BuilderName: "dante-test", DPFEnabled: true,
			})
			assert.NilError(t, err)
			assert.Assert(t, slices.Contains(result.Images, "nico"))
			assert.Assert(t, slices.Contains(result.Images, "forge-dpu-agent"))
			assert.Equal(t, slices.Contains(result.Images, "machine-validation"), target != "images")
			assert.Assert(t, !slices.Contains(result.Images, "boot-artifacts-aarch64"))
			assert.Equal(t, slices.Contains(result.Images, "boot-artifacts-x86_64"), target == "images-all")
		})
	}
}
