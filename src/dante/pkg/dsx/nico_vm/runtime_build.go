// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_vm

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// BuildVMRuntime packages simulation artifacts from an existing disk build.
// It never rebuilds disks, starts machines, or contacts Kubernetes.
func BuildVMRuntime(req vmtypes.RuntimeBuildConfig) (vmtypes.RuntimeBuildResult, error) {
	return NewLocalClient().BuildVMRuntime(req)
}

func (c Client) BuildVMRuntime(req vmtypes.RuntimeBuildConfig) (vmtypes.RuntimeBuildResult, error) {
	result := vmtypes.RuntimeBuildResult{}
	if err := ValidateVMBundle(req.Bundle, true); err != nil {
		return result, err
	}
	if err := ValidateWorkingDirectory(req.WorkingDirectory); err != nil {
		return result, err
	}
	if !req.ImageRegistry.Enabled() {
		return result, fmt.Errorf("image_registry is required for the published PXE builder")
	}
	runtime := filepath.Join(req.WorkingDirectory, "dpf/runtime")
	result = vmtypes.RuntimeBuildResult{WorkingDirectory: req.WorkingDirectory, DeploymentStackPath: filepath.Join(runtime, "source/examples/nico-local-dpf/deploy-vm.yaml"), ReceiptPath: filepath.Join(runtime, "runtime-artifacts.json")}
	if danteexec.DefaultExecMode == "dry-run" {
		return result, danteexec.RecordActionEvent("build NICo VM runtime artifacts", map[string]any{"working_directory": req.WorkingDirectory, "build_vm_disks": false, "deploy": false})
	}
	if err := c.authenticateBuildRegistry(req.ImageRegistry); err != nil {
		return result, err
	}
	archive, digest, err := DPFArchive()
	if err != nil {
		return result, err
	}
	snapshot := filepath.Join(req.WorkingDirectory, "dpf/snapshots", digest)
	if err := c.stageBuildArchive(snapshot, archive); err != nil {
		return result, err
	}
	env, err := vmRuntimeBuildEnvironment(req)
	if err != nil {
		return result, err
	}
	script := vmRuntimeBuildScript(req.WorkingDirectory, snapshot)
	output, err := c.runWithEnv(script, env)
	if err != nil {
		return result, err
	}
	if err := c.requireRuntimeReceipt(result.ReceiptPath); err != nil {
		return result, err
	}
	if env["DANTE_DPF_RUNTIME_CACHE_PUBLISH"] == "true" {
		result.CacheImages, err = runtimeCacheReferences(output, env)
		if err != nil {
			return result, err
		}
	}
	result.BundleReference, err = c.publishVMBundle(req.Bundle, req.WorkingDirectory, snapshot)
	if err != nil {
		return result, err
	}
	result.Complete = true
	return result, nil
}

// requireRuntimeReceipt repeats the final check of the runtime build script,
// so that a script that stopped early, for example after a nested command
// consumed the streamed script on stdin, can never be reported as a completed
// build.
func (c Client) requireRuntimeReceipt(path string) error {
	if _, err := c.run("test -s " + shellQuote(path)); err != nil {
		return fmt.Errorf("runtime build did not write its receipt %s: %w", path, err)
	}
	return nil
}

// vmRuntimeBuildScript returns the script that packages the runtime
// artifacts. DANTE streams it to bash on stdin, so every nested command reads
// from /dev/null: a child that read stdin would consume the rest of the
// script, and bash would then exit 0 without recording the receipt.
func vmRuntimeBuildScript(workingDirectory, snapshot string) string {
	return fmt.Sprintf(`set -euo pipefail
export PATH="$HOME/.local/bin:$HOME/bin:/usr/local/bin:/snap/bin:$PATH"
working=%s
runtime="$working/dpf/runtime"
snapshot=%s
[[ ! -L "$working/dpf" && ! -L "$runtime" && -f "$runtime/.dante-owned" && ! -L "$runtime/.dante-owned" && $(cat "$runtime/.dante-owned") == "$runtime" ]] || { echo 'existing owned VM image workspace required' >&2; exit 1; }
exec 9>"$working/dpf/lifecycle.lock"
flock -n 9
[[ ! -e "$runtime/activated" && ! -e "$runtime/stack-owned" && ! -e "$runtime/destroyed" ]] || { echo 'runtime artifact builds require an inactive VM workspace' >&2; exit 1; }
source "$runtime/environment"
export DANTE_DPF_RUNTIME="$runtime"
python3 - "$runtime/source/dante/configure-vm-cache.py" "$VM_STATE_DIR" <<'PY'
import runpy, sys
from pathlib import Path
runpy.run_path(sys.argv[1])['configure_project'](Path(sys.argv[2]))
PY
example="$DANTE_DPF_SOURCE/examples/nico-local-dpf"
source "$DANTE_DPF_SOURCE/dante/image-cache.sh"
source "$DANTE_DPF_SOURCE/dante/pxe-cache.sh"
: "${DANTE_DPF_PXE_BUILDER_CACHE_IMAGE:?published PXE builder is required}"
builder_image=${NICO_LOCAL_PXE_BUILDER_IMAGE:-nico-local-pxe-builder:nico-local}
dante_pull_cached_image "$DANTE_DPF_PXE_BUILDER_CACHE_IMAGE" "$(dante_dpf_native_platform)" "$builder_image" </dev/null || { echo 'published PXE builder unavailable; no container build fallback' >&2; exit 1; }
export DANTE_DPF_PREPARED_PXE_BUILDER="$builder_image"
python3 "$snapshot/dante/deployment_stack.py" "$example/vm.yaml" "$example/deploy-vm.yaml" </dev/null
rm -f "$runtime/runtime-artifacts.json"
bash "$snapshot/dante/build-runtime.sh" </dev/null
python3 "$snapshot/dante/runtime_artifacts.py" record "$runtime" </dev/null
if [[ -n ${DANTE_DPF_CNI_CACHE_IMAGE:-} ]]; then
  printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-ovs-cni %%s\n' "$DANTE_DPF_CNI_CACHE_IMAGE"
fi
test -s "$runtime/runtime-artifacts.json" || { echo 'runtime build finished without writing runtime-artifacts.json' >&2; exit 1; }
`, shellQuote(workingDirectory), shellQuote(snapshot))
}

func vmRuntimeBuildEnvironment(req vmtypes.RuntimeBuildConfig) (map[string]string, error) {
	env, err := DPFImageCacheEnvironment(req.ImageRegistry, "")
	if err != nil {
		return nil, err
	}
	if req.RegistryInsecure != nil && *req.RegistryInsecure {
		allowHTTPBuildRegistry(env, req.ImageRegistry.Repository)
	}
	enabled := req.ArtifactCache != nil && *req.ArtifactCache
	publish := enabled && req.ImageRegistry.ArtifactPublish != nil && *req.ImageRegistry.ArtifactPublish
	env["DANTE_DPF_RUNTIME_CACHE_PUBLISH"] = strconv.FormatBool(publish)
	if !enabled {
		for _, key := range []string{"DANTE_DPF_CNI_CACHE_IMAGE", "DANTE_DPF_PXE_STATIC_CACHE_IMAGE", "DANTE_DPF_PXE_FINAL_CACHE_IMAGE"} {
			env[key] = ""
		}
		// Disable helper restores as well as publication.
		env["DANTE_VM_ARTIFACT_REGISTRY"] = ""
		env["DANTE_VM_ARTIFACT_PUBLISH"] = "false"
		env["DANTE_VM_ARTIFACT_TAG"] = ""
	}
	return env, nil
}

func runtimeCacheReferences(output string, env map[string]string) (map[string]string, error) {
	refs := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		if marker, ok := strings.CutPrefix(line, "DANTE_DPF_PXE_IMAGE="); ok {
			key, ref, found := strings.Cut(marker, " ")
			if found {
				refs[key] = ref
			}
		}
	}
	result := map[string]string{}
	for key, variable := range map[string]string{"nico-dpf-pxe-static": "DANTE_DPF_PXE_STATIC_CACHE_IMAGE", "nico-dpf-pxe-artifacts": "DANTE_DPF_PXE_FINAL_CACHE_IMAGE", "nico-dpf-ovs-cni": "DANTE_DPF_CNI_CACHE_IMAGE"} {
		ref, base := refs[key], env[variable]
		if base == "" || (key == "nico-dpf-ovs-cni" && ref != base) ||
			(key != "nico-dpf-ovs-cni" && (!strings.HasPrefix(ref, base+"-inputs") || !runtimeInputDigest.MatchString(strings.TrimPrefix(ref, base+"-inputs")))) {
			return nil, fmt.Errorf("runtime build did not return the selected input-addressed %s", key)
		}
		result[key] = ref
	}
	return result, nil
}

var runtimeInputDigest = regexp.MustCompile(`^[a-f0-9]{32}$`)
