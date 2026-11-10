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
	"strings"
	"testing"
)

func TestVMImageBuildDryRunDoesNotCreateWorkspace(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	defer func() { danteexec.DefaultExecMode = old }()
	dir := filepath.Join(t.TempDir(), "vm-images")
	result, err := BuildVMImages(vmtypes.ImageBuildConfig{WorkingDirectory: dir, SourcePath: "/test/nico", VMBinaryPath: "/test/bin/vm", ScoutBinaryPath: "/test/forge-scout", Registry: "127.0.0.1:5000/test", ImageTag: "v1", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/test/team"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete {
		t.Fatal("dry-run claimed completed images")
	}
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("dry-run created workspace")
	}
}

func TestVMImageBuildKeepsBundleContainerInputsWhileDisablingArtifactReuse(t *testing.T) {
	config := cachetypes.Config{Repository: "nvcr.io/test/team", ArtifactTag: "bundle-1.0.3",
		Images: map[string]cachetypes.Reference{"nico-dpf-pxe-builder": {Path: "custom-builder", Tag: "published-bundle-1.0.3"}}}
	env, err := vmImageBuildEnvironment(config, false)
	if err != nil {
		t.Fatal(err)
	}
	if env["DANTE_VM_ARTIFACT_REGISTRY"] != "" || env["DANTE_VM_ARTIFACT_PUBLISH"] != "false" || env["DANTE_VM_ARTIFACT_TAG"] != "" {
		t.Fatalf("standalone disk build retained partial artifact configuration: %v", env)
	}
	if env["DANTE_DPF_PXE_BUILDER_CACHE_IMAGE"] != "nvcr.io/test/team/custom-builder:published-bundle-1.0.3" {
		t.Fatal("standalone disk build lost the selected bundle's container input")
	}
	if config.ArtifactTag != "bundle-1.0.3" {
		t.Fatal("standalone disk build changed the caller's bundle selection")
	}
}

func TestVMImageBuildArtifactCacheIsExplicitAndPreservesPublicationPolicy(t *testing.T) {
	for _, publish := range []bool{false, true} {
		env, err := vmImageBuildEnvironment(cachetypes.Config{Repository: "nvcr.io/test/team", ArtifactPublish: &publish}, true)
		if err != nil {
			t.Fatal(err)
		}
		if env["DANTE_VM_ARTIFACT_REGISTRY"] != "nvcr.io/test/team" || (env["DANTE_VM_ARTIFACT_PUBLISH"] == "true") != publish {
			t.Fatalf("artifact cache changed publication policy: %v", env)
		}
	}
	publish := true
	if _, err := vmImageBuildEnvironment(cachetypes.Config{Repository: "nvcr.io/test/team", ArtifactTag: "bundle-1.0.3", ArtifactPublish: &publish}, true); err == nil {
		t.Fatal("artifact cache accepted writes to an immutable bundle")
	}
}

func TestVMImageBuildRejectsInvalidAcceleratorBeforeDryRun(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	defer func() { danteexec.DefaultExecMode = old }()
	request := vmtypes.ImageBuildConfig{WorkingDirectory: filepath.Join(t.TempDir(), "vm-images"), SourcePath: "/test/nico", VMBinaryPath: "/test/bin/vm", ScoutBinaryPath: "/test/forge-scout", Registry: "127.0.0.1:5000/test", ImageTag: "v1", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/test/team"}}
	request.Accelerator = "hvf"
	if _, err := BuildVMImages(request); err == nil {
		t.Fatal("accepted unsupported accelerator")
	}
	setup := true
	request.Accelerator, request.SetupDaemon = "tcg", &setup
	if _, err := BuildVMImages(request); err == nil {
		t.Fatal("accepted full KVM daemon setup for a TCG build")
	}
	request.SetupDaemon = nil
	if _, err := BuildVMImages(request); err != nil {
		t.Fatalf("TCG dry run failed: %v", err)
	}
}

func TestNativeAMDImageBuildRequiresSharedARMDPUDisks(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = old })
	request := vmtypes.ImageBuildConfig{WorkingDirectory: filepath.Join(t.TempDir(), "vm-images"), SourcePath: "/test/nico", VMBinaryPath: "/test/bin/vm", ScoutBinaryPath: "/test/forge-scout", Registry: "127.0.0.1:5000/test", ImageTag: "v1", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/test/team"}, Architecture: "amd64", ImageBuilder: "native", NativeBuilderImage: "sha256:" + strings.Repeat("a", 64)}
	if _, err := BuildVMImages(request); err == nil {
		t.Fatal("native AMD64 build accepted absent shared DPU disks")
	}
	request.SharedDPUImages = map[string]string{"dpu-os": "nvcr.io/test/team/os@sha256:" + strings.Repeat("a", 64), "dpu-target": "nvcr.io/test/team/target@sha256:" + strings.Repeat("b", 64)}
	if _, err := BuildVMImages(request); err != nil {
		t.Fatalf("valid AMD64 native plan rejected: %v", err)
	}
	request.Architecture = "arm64"
	if _, err := BuildVMImages(request); err == nil {
		t.Fatal("ARM64 build accepted another profile's shared disks")
	}
	request.Architecture = "amd64"
	request.SharedDPUImages["dpu-os"] = "nvcr.io/test/team/os:mutable"
	if _, err := BuildVMImages(request); err == nil {
		t.Fatal("native AMD64 build accepted a mutable shared DPU disk")
	}
}

func TestVMImageBuildRejectsBMCContainerFallback(t *testing.T) {
	dir := t.TempDir()
	adapter := filepath.Join(dir, "dante")
	if err := os.MkdirAll(adapter, 0755); err != nil {
		t.Fatal(err)
	}
	script, err := adapterAssets.ReadFile("assets/adapter/build-bmc.sh")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"build-bmc.sh": string(script), "image-cache.sh": "dante_dpf_native_platform() { echo linux/arm64; }; dante_pull_cached_image() { return 3; }\n", "pxe-cache.sh": "", "bmc-cache.sh": "dante_bmc_cache_eligible() { return 0; }\n"}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(adapter, name), []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", filepath.Join(adapter, "build-bmc.sh"))
	cmd.Env = append(os.Environ(), "DANTE_DPF_SOURCE="+dir, "DANTE_DPF_REGISTRY=localhost:5000", "DANTE_DPF_REPOSITORY=test", "DANTE_DPF_BMC_CACHE_IMAGE=nvcr.io/test/bmc:v1", "DANTE_DPF_VM_IMAGES_ONLY=true")
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "container build fallback is disabled") {
		t.Fatalf("fallback was not blocked: %v %s", err, output)
	}
}

func TestVMImageBuildAdapters(t *testing.T) {
	command := exec.Command("python3", "dpf_test_assets/image_build_test.py", "assets/adapter")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("VM image build adapters: %v\n%s", err, output)
	}
}

func TestNativeVMImageRecipeAdapters(t *testing.T) {
	command := exec.Command("python3", "dpf_test_assets/native_image_recipes_test.py", "-v")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("native VM image recipe adapters: %v\n%s", err, output)
	}
}

func TestVMImageDriverBuildsOnlySelectedKernel(t *testing.T) {
	command := exec.Command("python3", "dpf_test_assets/mlx5_driver_test.py", "-v")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("VM driver installer kernel selection: %v\n%s", err, output)
	}
}

func TestVMImageBuildNativeEnvironmentRequiresImmutableSelection(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	defer func() { danteexec.DefaultExecMode = old }()
	request := vmtypes.ImageBuildConfig{WorkingDirectory: filepath.Join(t.TempDir(), "vm-images"), SourcePath: "/test/nico", VMBinaryPath: "/test/bin/vm", ScoutBinaryPath: "/test/forge-scout", Registry: "127.0.0.1:5000/test", ImageTag: "v1", ImageRegistry: cachetypes.Config{Repository: "nvcr.io/test/team"}}
	// This fixture builds ARM guests locally; AMD shared DPU inputs are covered separately.
	request.Architecture = "arm64"
	request.BFBMode = "repository"
	request.ImageBuilder = "unknown"
	if _, err := BuildVMImages(request); err == nil {
		t.Fatal("accepted unknown disk provisioning implementation")
	}
	request.ImageBuilder = "native"
	for _, reference := range []string{"", "native-builder:latest", "sha256:abc", "nvcr.io/test/team/builder@sha256:" + strings.Repeat("A", 64)} {
		request.NativeBuilderImage = reference
		if _, err := BuildVMImages(request); err == nil {
			t.Fatalf("accepted mutable or invalid native builder: %s", reference)
		}
	}
	for _, reference := range []string{"sha256:" + strings.Repeat("a", 64), "nvcr.io/test/team/builder@sha256:" + strings.Repeat("b", 64)} {
		request.NativeBuilderImage = reference
		result, err := BuildVMImages(request)
		if err != nil || result.Complete {
			t.Fatalf("native builder dry run failed or claimed completion: %+v %v", result, err)
		}
	}
	if _, err := os.Stat(request.WorkingDirectory); !os.IsNotExist(err) {
		t.Fatal("native dry run created a workspace")
	}
}

// DANTE streams the image build script to bash on stdin. Nested scripts that
// read stdin must not consume the rest of it.
func TestImageBuildScriptSurvivesNestedStdinReaders(t *testing.T) {
	for _, test := range []struct {
		name       string
		redirected bool
	}{{name: "redirected", redirected: true}, {name: "without redirects fails", redirected: false}} {
		t.Run(test.name, func(t *testing.T) {
			working := t.TempDir()
			runtime := filepath.Join(working, "dpf/runtime")
			snapshot := filepath.Join(working, "dpf/snapshots/test")
			reader := "cat >/dev/null\n"
			files := map[string]string{
				filepath.Join(runtime, ".dante-owned"):                                          runtime + "\n",
				filepath.Join(runtime, "environment"):                                           "export DANTE_TEST_ENVIRONMENT=1\n",
				filepath.Join(runtime, "source/devices/mlx5/cmd/mlx5-device-uefi/build-rom.sh"): reader,
				filepath.Join(runtime, "source/dante/build.sh"):                                 reader,
				filepath.Join(snapshot, "dante/reset-runtime.sh"):                               reader,
				filepath.Join(snapshot, "dante/configure.py"):                                   "import sys\nsys.stdin.read()\n",
				filepath.Join(working, "input/vm"):                                              "vm binary\n",
				filepath.Join(working, "input/forge-scout"):                                     "scout\n",
			}
			for name, content := range files {
				if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, []byte(content), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			script := vmImageBuildScript(working, snapshot, filepath.Join(working, "input/vm"), filepath.Join(working, "input/forge-scout"), "")
			if !test.redirected {
				script = strings.ReplaceAll(script, " </dev/null", "")
			}
			cmd := exec.Command("bash", "-s")
			cmd.Stdin = strings.NewReader(remoteShellPrefix() + script + "echo DANTE_TEST_IMAGE_BUILD_FINISHED\n")
			output, err := cmd.CombinedOutput()
			finished := strings.Contains(string(output), "DANTE_TEST_IMAGE_BUILD_FINISHED")
			if test.redirected && (err != nil || !finished) {
				t.Fatalf("image build script stopped early: %v\n%s", err, output)
			}
			if !test.redirected && finished {
				t.Fatalf("a nested stdin reader did not consume the script; the test proves nothing:\n%s", output)
			}
		})
	}
}
