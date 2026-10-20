// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strings"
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
		if env["DANTE_VM_ARTIFACT_REGISTRY"] != config.Repository || (env["DANTE_VM_ARTIFACT_PUBLISH"] == "true") != publish || env["DANTE_VM_ARTIFACT_TAG"] != "" || env["DANTE_VM_IMAGES_JSON"] != "" || len(env) != 4 {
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

func TestPublishedVMImageEnvironment(t *testing.T) {
	images := map[string]string{}
	for _, name := range []string{"host-blank", "host-os", "dpu-target", "dpu-os", "fabric", "bmc-arm64"} {
		images[name] = "nvcr.io/org/team/nico-vm-" + name + "@sha256:" + strings.Repeat("a", 64)
	}
	config := cachetypes.Config{Repository: "nvcr.io/org/team", VMImages: images}
	env, err := VMArtifactCacheEnvironment(config)
	if err != nil {
		t.Fatal(err)
	}
	var selected map[string]string
	if err := json.Unmarshal([]byte(env["DANTE_VM_IMAGES_JSON"]), &selected); err != nil || len(selected) != 6 || selected["host-os"] != images["host-os"] {
		t.Fatalf("published disks were not retained: %v %v", selected, err)
	}
	images["bmc-amd64"] = images["bmc-arm64"]
	delete(images, "bmc-arm64")
	if _, err := VMArtifactCacheEnvironment(config); err != nil {
		t.Fatalf("AMD64 host profile rejected: %v", err)
	}
	images["bmc-arm64"] = images["bmc-amd64"]
	if _, err := VMArtifactCacheEnvironment(config); err == nil {
		t.Fatal("mixed host profile catalogs accepted")
	}
	delete(images, "bmc-amd64")
	for _, invalid := range []string{"nvcr.io/other/team/image@sha256:" + strings.Repeat("a", 64), "nvcr.io/org/team/image:mutable", "nvcr.io/org/team/image@sha256:bad", "$(id)"} {
		images["host-os"] = invalid
		if _, err := VMArtifactCacheEnvironment(config); err == nil {
			t.Fatalf("invalid immutable disk accepted: %q", invalid)
		}
	}
	delete(images, "host-os")
	if _, err := VMArtifactCacheEnvironment(config); err == nil {
		t.Fatal("partial disk catalog accepted")
	}
	images["host-os"] = selected["host-os"]
	publish := true
	config.ArtifactPublish = &publish
	if _, err := VMArtifactCacheEnvironment(config); err == nil {
		t.Fatal("published disk selection allowed cache publication")
	}
	config.ArtifactPublish = nil
	config.Repository = ""
	if _, err := VMArtifactCacheEnvironment(config); err == nil {
		t.Fatal("published disk selection allowed no registry")
	}
}

func TestVMArtifactBundleEnvironment(t *testing.T) {
	for _, tag := range []string{"bundle-1.0.3", "_UPPER..01.", strings.Repeat("a", 128)} {
		config := cachetypes.Config{Repository: "nvcr.io/org/team", ArtifactTag: tag}
		env, err := VMArtifactCacheEnvironment(config)
		if err != nil || env["DANTE_VM_ARTIFACT_TAG"] != tag || env["DANTE_VM_ARTIFACT_PUBLISH"] != "false" {
			t.Fatalf("bundle tag %q: environment=%v error=%v", tag, env, err)
		}
	}
	publish := true
	for _, config := range []cachetypes.Config{
		{Repository: "nvcr.io/org/team", ArtifactTag: "bundle-1.0.3", ArtifactPublish: &publish},
		{ArtifactTag: "bundle-1.0.3"},
		{Repository: "nvcr.io/org/team", ArtifactTag: "invalid/tag"},
		{Repository: "nvcr.io/org/team", ArtifactTag: "tag\n"},
		{Repository: "nvcr.io/org/team", ArtifactTag: strings.Repeat("a", 129)},
	} {
		if _, err := VMArtifactCacheEnvironment(config); err == nil {
			t.Fatalf("invalid bundle selection accepted: %+v", config)
		}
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
