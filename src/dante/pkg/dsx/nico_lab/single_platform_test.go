// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func TestSinglePlatformInventorySeparatesRuntimeAndGuestPayloads(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			req := BuildImagesRequest{SinglePlatform: true, Architecture: arch, Target: "images-all", DPFEnabled: true, IncludeMachineATron: true, Tag: strings.Repeat("a", 40), ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
			images, err := ImageInventory(req)
			if err != nil {
				t.Fatal(err)
			}
			found := map[string]bool{}
			for _, image := range images {
				found[image.Key] = true
				if image.Platform != "linux/"+arch {
					t.Errorf("%s has platform %s", image.Key, image.Platform)
				}
				if image.Key == "nico-buildcontainer-"+otherArchitecture(arch) || image.Key == "nico-runtime-container-"+otherArchitecture(arch) {
					t.Errorf("unexpected opposite native base: %s", image.Key)
				}
			}
			for _, key := range []string{"nico", "machine-validation", "machine-validation-runner", "boot-artifacts-x86_64", "machine-a-tron", "nico-dpf-forge-dpu-agent", "nico-dpf-carbide-fmds", "nico-dpf-arm64-builder", "nico-buildcontainer-" + arch} {
				if !found[key] {
					t.Errorf("missing %s", key)
				}
			}
			if found["nico-dpf-build-artifacts"] != (arch == "arm64") {
				t.Fatal("ARM guest artifact must be published only by ARM worker")
			}
			args := strings.Join(buildImagesMakeArgs(req, arch), " ")
			for _, selector := range []string{"NICO_ARCHES=", "BOOT_ARTIFACTS_ARCHES=", "DPU_ARCHES="} {
				if !strings.Contains(args, selector+arch) {
					t.Errorf("missing native selector %s in %s", selector, args)
				}
			}
			if strings.Contains(args, "require-nico-amd64=") != (arch == "arm64") {
				t.Fatal("only ARM prerequisite consumer bypasses upstream guard")
			}
		})
	}
}

func otherArchitecture(arch string) string {
	if arch == "arm64" {
		return "amd64"
	}
	return "arm64"
}

func TestSinglePlatformAMDCacheDoesNotExtractARMArtifact(t *testing.T) {
	req := BuildImagesRequest{SinglePlatform: true, Architecture: "amd64", Target: "images-all", DPFEnabled: true, Tag: strings.Repeat("a", 40), Registry: "localhost:5000/nico", SourcePath: "/source", BuilderName: "native", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}}
	script, err := renderCachedBuild(req, "amd64", "echo source-build\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"docker create --pull=never --platform linux/arm64", "/nico-dpf-build-artifacts:", "target-arm64-local/aarch64-unknown-linux-gnu/release"} {
		if strings.Contains(script, forbidden) {
			t.Errorf("AMD cache script includes guest artifact operation %s", forbidden)
		}
	}
	if !strings.Contains(script, "helm package") || !strings.Contains(script, "native-dpf-cross:") {
		t.Fatal("AMD cache script lost charts or native cross compiler publication")
	}
}

func TestNativeValidationRunnerBuildFollowsPayloadArchive(t *testing.T) {
	req := BuildImagesRequest{SinglePlatform: true, Architecture: "arm64", Target: "images-all", Registry: "localhost:5000/nico", Tag: "source", BuilderName: "native"}
	script := renderBuildImagesCommands(req, "/source", "native", "localhost:5000", "arm64", buildImagesMakeArgs(req, "arm64"))
	// The command is shell quoted; inspect the direct source fragment instead.
	runner := renderNativeValidationRunner(req, "arm64")
	if !strings.Contains(runner, "CONTAINER_RUNTIME_X86_64=localhost:5000/nico/nico-runtime-container:source-arm64") {
		t.Fatal("standalone runner did not select native ARM base")
	}
	if strings.Index(script, "make ") > strings.Index(script, "Dockerfile.machine-validation-runner") {
		t.Fatal("standalone runtime must replace AMD runner only after Make saves guest payload")
	}
	if strings.Contains(renderBaseImageCacheCommands(req), "linux/amd64") {
		t.Fatal("ARM runtime cache must not replace prerequisite AMD runner before archive creation")
	}
}
