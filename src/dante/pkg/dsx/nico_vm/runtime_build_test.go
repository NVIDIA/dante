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

// DANTE streams the runtime build script to bash on stdin. A nested build
// script that reads stdin must not consume the rest of it: the receipt must
// still be recorded, or the build must fail.
func TestRuntimeBuildScriptSurvivesNestedStdinReaders(t *testing.T) {
	for _, test := range []struct {
		name     string
		recorder string
		wantErr  bool
	}{
		{name: "receipt recorded", recorder: "import pathlib, sys\npathlib.Path(sys.argv[2], 'runtime-artifacts.json').write_text('{}\\n')\n"},
		{name: "missing receipt fails", recorder: "", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			working := t.TempDir()
			runtime := filepath.Join(working, "dpf/runtime")
			snapshot := filepath.Join(working, "dpf/snapshots/test")
			source := filepath.Join(working, "source")
			files := map[string]string{
				filepath.Join(runtime, ".dante-owned"):                       runtime + "\n",
				filepath.Join(runtime, "environment"):                        "export DANTE_DPF_SOURCE=" + source + "\nexport VM_STATE_DIR=" + filepath.Join(working, "state") + "\n",
				filepath.Join(runtime, "source/dante/configure-vm-cache.py"): "def configure_project(path):\n    pass\n",
				filepath.Join(source, "dante/image-cache.sh"):                "dante_pull_cached_image() { cat >/dev/null; }\n",
				filepath.Join(source, "dante/pxe-cache.sh"):                  "dante_dpf_native_platform() { echo linux/arm64; }\n",
				filepath.Join(snapshot, "dante/deployment_stack.py"):         "import sys\nsys.stdin.read()\n",
				filepath.Join(snapshot, "dante/build-runtime.sh"):            "cat >/dev/null\n",
				filepath.Join(snapshot, "dante/runtime_artifacts.py"):        "import sys\nsys.stdin.read()\n" + test.recorder,
			}
			for name, content := range files {
				if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("bash", "-s")
			cmd.Stdin = strings.NewReader(remoteShellPrefix() + vmRuntimeBuildScript(working, snapshot))
			cmd.Env = append(os.Environ(), "DANTE_DPF_PXE_BUILDER_CACHE_IMAGE=registry.invalid/pxe-builder:test", "DANTE_DPF_CNI_CACHE_IMAGE=")
			output, err := cmd.CombinedOutput()
			_, statErr := os.Stat(filepath.Join(runtime, "runtime-artifacts.json"))
			if test.wantErr {
				if err == nil {
					t.Fatalf("runtime build without a receipt succeeded:\n%s", output)
				}
				return
			}
			if err != nil || statErr != nil {
				t.Fatalf("runtime build did not record its receipt: %v, %v\n%s", err, statErr, output)
			}
		})
	}
}

// The Go-side receipt check is what catches a runtime build script that
// stopped early with status 0, because the in-script check can be consumed
// by the same nested stdin reader.
func TestRuntimeBuildRequiresANonEmptyReceipt(t *testing.T) {
	receipt := filepath.Join(t.TempDir(), "runtime-artifacts.json")
	client := NewLocalClient()
	if err := client.requireRuntimeReceipt(receipt); err == nil || !strings.Contains(err.Error(), "did not write its receipt") {
		t.Fatalf("missing receipt accepted: %v", err)
	}
	if err := os.WriteFile(receipt, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := client.requireRuntimeReceipt(receipt); err == nil {
		t.Fatal("empty receipt accepted")
	}
	if err := os.WriteFile(receipt, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := client.requireRuntimeReceipt(receipt); err != nil {
		t.Fatalf("recorded receipt rejected: %v", err)
	}
}
