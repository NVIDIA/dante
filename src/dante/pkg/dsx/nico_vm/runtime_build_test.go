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

func TestBuildVMRuntimeDryRunDoesNotCreateWorkspace(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	directory := filepath.Join(t.TempDir(), "missing")
	result, err := BuildVMRuntime(vmtypes.RuntimeBuildConfig{WorkingDirectory: directory, ImageRegistry: cachetypes.Config{Repository: "nvcr.io/example/team"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Complete {
		t.Fatal("dry-run reported a completed build")
	}
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatalf("dry-run created workspace: %v", err)
	}
}
func TestRuntimeArtifactBoundary(t *testing.T) {
	cmd := exec.Command("python3", "dpf_test_assets/runtime_artifacts_test.py", "assets/adapter")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("runtime artifact tests: %v\n%s", err, output)
	}
}

func TestRuntimePublicationClosure(t *testing.T) {
	cmd := exec.Command("python3", "dpf_test_assets/runtime_publication_test.py", "assets/adapter")
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("runtime publication tests: %v\n%s", err, output)
	}
}

func TestRuntimeCacheEnvironmentPublicationIsExplicit(t *testing.T) {
	for _, mode := range []struct {
		name             string
		enabled, publish bool
	}{{"default", false, true}, {"read-only", true, false}, {"publisher", true, true}} {
		t.Run(mode.name, func(t *testing.T) {
			env, err := vmRuntimeBuildEnvironment(vmtypes.RuntimeBuildConfig{ArtifactCache: &mode.enabled, ImageRegistry: cachetypes.Config{Repository: "nvcr.io/test/team", ArtifactPublish: &mode.publish}})
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"DANTE_DPF_CNI_CACHE_IMAGE", "DANTE_DPF_PXE_STATIC_CACHE_IMAGE", "DANTE_DPF_PXE_FINAL_CACHE_IMAGE"} {
				if (env[key] != "") != mode.enabled {
					t.Fatalf("unexpected %s: %q", key, env[key])
				}
			}
			if (env["DANTE_DPF_RUNTIME_CACHE_PUBLISH"] == "true") != (mode.enabled && mode.publish) {
				t.Fatalf("publication policy: %+v", env)
			}
			if (env["DANTE_VM_ARTIFACT_REGISTRY"] != "") != mode.enabled {
				t.Fatalf("helper restore policy: %+v", env)
			}
			if (env["DANTE_VM_ARTIFACT_PUBLISH"] == "true") != (mode.enabled && mode.publish) {
				t.Fatalf("helper publication policy: %+v", env)
			}
		})
	}
}

func TestRuntimeCacheReferencesRequireEverySelectedInput(t *testing.T) {
	base := "nvcr.io/test/team/nico:v1"
	env := map[string]string{"DANTE_DPF_PXE_STATIC_CACHE_IMAGE": base + "-static", "DANTE_DPF_PXE_FINAL_CACHE_IMAGE": base + "-final", "DANTE_DPF_CNI_CACHE_IMAGE": base + "-cni-inputs" + strings.Repeat("a", 64)}
	output := "DANTE_DPF_PXE_IMAGE=nico-dpf-pxe-static " + env["DANTE_DPF_PXE_STATIC_CACHE_IMAGE"] + "-inputs" + strings.Repeat("b", 32) + "\nDANTE_DPF_PXE_IMAGE=nico-dpf-pxe-artifacts " + env["DANTE_DPF_PXE_FINAL_CACHE_IMAGE"] + "-inputs" + strings.Repeat("c", 32) + "\nDANTE_DPF_PXE_IMAGE=nico-dpf-ovs-cni " + env["DANTE_DPF_CNI_CACHE_IMAGE"] + "\n"
	refs, err := runtimeCacheReferences(output, env)
	if err != nil || len(refs) != 3 {
		t.Fatalf("%+v %v", refs, err)
	}
	for _, bad := range []string{"", strings.Replace(output, base, base+"-wrong", 1), strings.Replace(output, strings.Repeat("b", 32), strings.Repeat("b", 64), 1)} {
		if _, err := runtimeCacheReferences(bad, env); err == nil {
			t.Fatal("accepted incomplete or unrelated runtime cache output")
		}
	}
}

func TestRuntimeReadOnlyCacheSkipsPublication(t *testing.T) {
	for _, test := range []struct{ script, function string }{{"pxe-cache.sh", "dante_dpf_publish_static"}, {"pxe-cache.sh", "dante_dpf_publish_final"}, {"image-cache.sh", "dante_dpf_publish_cni"}} {
		script := "source assets/adapter/" + test.script + "; dante_publish_cached_image() { echo unexpected-docker; return 99; }; docker() { echo unexpected-docker; return 99; }; export DANTE_DPF_RUNTIME_CACHE_PUBLISH=false DANTE_DPF_CNI_CACHE_IMAGE=nvcr.io/test/cni:v1 DANTE_DPF_STATIC_CACHE_REFERENCE=nvcr.io/test/static:v1 DANTE_DPF_FINAL_CACHE_REFERENCE=nvcr.io/test/final:v1; " + test.function + " local:test"
		cmd := exec.Command("bash", "-c", script)
		output, err := cmd.CombinedOutput()
		if err != nil || strings.Contains(string(output), "unexpected-docker") {
			t.Fatalf("%s unexpectedly published: %v %s", test.function, err, output)
		}
	}
}

func TestRuntimeSourceBuildClearsInheritedArtifactTag(t *testing.T) {
	disabled := false
	env, err := vmRuntimeBuildEnvironment(vmtypes.RuntimeBuildConfig{
		ArtifactCache: &disabled,
		ImageRegistry: cachetypes.Config{Repository: "nvcr.io/test/team", ArtifactTag: "bundle-1.0.3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if env["DANTE_VM_ARTIFACT_REGISTRY"] != "" || env["DANTE_VM_ARTIFACT_TAG"] != "" || env["DANTE_VM_ARTIFACT_PUBLISH"] != "false" {
		t.Fatalf("disabled artifact cache still selects a helper registry: %+v", env)
	}
	if env["DANTE_DPF_PXE_BUILDER_CACHE_IMAGE"] == "" {
		t.Fatal("source builds still require the selected PXE builder container")
	}
}
