// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_vm

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// BuildVMRuntime packages simulation artifacts from an existing disk build.
// It never rebuilds disks, starts machines, or contacts Kubernetes.
func BuildVMRuntime(req vmtypes.RuntimeBuildConfig) (vmtypes.RuntimeBuildResult, error) {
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
	if err := imagecache.AuthenticateLocal(req.ImageRegistry); err != nil {
		return result, err
	}
	archive, digest, err := DPFArchive()
	if err != nil {
		return result, err
	}
	snapshot := filepath.Join(req.WorkingDirectory, "dpf/snapshots", digest)
	stage := danteexec.Command("bash", "-c", StageArchiveCommand(snapshot))
	stage.Stdin = bytes.NewReader(archive)
	stage.Stdout = os.Stdout
	stage.Stderr = os.Stderr
	if err = stage.Run(); err != nil {
		return result, err
	}
	env, err := vmRuntimeBuildEnvironment(req)
	if err != nil {
		return result, err
	}
	script := fmt.Sprintf(`set -euo pipefail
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
dante_pull_cached_image "$DANTE_DPF_PXE_BUILDER_CACHE_IMAGE" "$(dante_dpf_native_platform)" "$builder_image" || { echo 'published PXE builder unavailable; no container build fallback' >&2; exit 1; }
export DANTE_DPF_PREPARED_PXE_BUILDER="$builder_image"
python3 "$snapshot/dante/deployment_stack.py" "$example/vm.yaml" "$example/deploy-vm.yaml"
rm -f "$runtime/runtime-artifacts.json"
bash "$snapshot/dante/build-runtime.sh"
python3 "$snapshot/dante/runtime_artifacts.py" record "$runtime"
if [[ -n ${DANTE_DPF_CNI_CACHE_IMAGE:-} ]]; then
  printf 'DANTE_DPF_PXE_IMAGE=nico-dpf-ovs-cni %%s\n' "$DANTE_DPF_CNI_CACHE_IMAGE"
fi
`, shellQuote(req.WorkingDirectory), shellQuote(snapshot))
	cmd := danteexec.Command("bash", "-c", script)
	cmd.Env = os.Environ()
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var output bytes.Buffer
	cmd.Stdout = io.MultiWriter(&output, os.Stdout)
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		return result, err
	}
	if env["DANTE_DPF_RUNTIME_CACHE_PUBLISH"] == "true" {
		result.CacheImages, err = runtimeCacheReferences(output.String(), env)
		if err != nil {
			return result, err
		}
	}
	result.BundleReference, err = publishVMBundle(req.Bundle, req.WorkingDirectory, snapshot)
	if err != nil {
		return result, err
	}
	result.Complete = true
	return result, nil
}

func vmRuntimeBuildEnvironment(req vmtypes.RuntimeBuildConfig) (map[string]string, error) {
	env, err := DPFImageCacheEnvironment(req.ImageRegistry, "")
	if err != nil {
		return nil, err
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
