// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os"
	"os/exec"
	"runtime"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func TestVMArtifactCacheEnvironment(t *testing.T) {
	for _, publish := range []bool{false, true} {
		config := cachetypes.Config{Repository: "nvcr.io/org/team", ArtifactPublish: &publish, NGCAPIKey: "not-exported"}
		env, err := VMArtifactCacheEnvironment(config)
		if err != nil {
			t.Fatal(err)
		}
		if env["DANTE_VM_ARTIFACT_REGISTRY"] != config.Repository || (env["DANTE_VM_ARTIFACT_PUBLISH"] == "true") != publish || len(env) != 2 {
			t.Fatalf("unexpected artifact environment: %v", env)
		}
	}
	if _, err := VMArtifactCacheEnvironment(cachetypes.Config{Repository: "https://nvcr.io/org/team"}); err == nil {
		t.Fatal("invalid registry accepted")
	}
	env, err := VMArtifactCacheEnvironment(cachetypes.Config{})
	if err != nil || env["DANTE_VM_ARTIFACT_REGISTRY"] != "" || env["DANTE_VM_ARTIFACT_PUBLISH"] != "false" {
		t.Fatalf("default cache must be disabled: %v, %v", env, err)
	}
}

func TestDPFCompletionProtocol(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the copied firmware helper uses Linux block-device interfaces")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required for completion protocol tests")
	}
	command := exec.Command("python3", "dpf_test_assets/completion_test.py", "-v")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("completion protocol tests: %v\n%s", err, output)
	}
}

func TestVMArtifactCacheBehavior(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required for artifact cache tests")
	}
	command := exec.Command("python3", "dpf_test_assets/artifact_cache_test.py", "-v")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("artifact cache tests: %v\n%s", err, output)
	}
}
