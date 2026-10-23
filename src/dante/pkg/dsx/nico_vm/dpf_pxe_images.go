// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/buildhost"
	"os"
	"path"
	"runtime"
	"strconv"
	"strings"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type DPFBuildPXEImagesRequest struct {
	BuildCache buildhost.Config

	RegistryInsecure     bool
	VMBinaryPath         string
	WorkingDirectory     string
	SourcePath           string
	ScoutBinaryPath      string
	PXEArtifactBaseImage string
	HostPXEArtifactImage string
	DPUVMIPath           string
	HostVMIPath          string
	Registry             string
	Tag                  string
	Architecture         string
	BuilderOnly          bool
	ImageRegistry        cachetypes.Config
}

func pxeImageRepositoryName(key string) string {
	if key == "nico-dpf-pxe-builder" {
		return "nico-local-pxe-builder"
	}
	return "nvmetal-carbide"
}

func pxeImageTag(key, tag string) string {
	switch key {
	case "nico-dpf-pxe-builder":
		return "nico-local"
	case "nico-dpf-pxe-static":
		return "nico-local-pxe-static"
	case "nico-dpf-pxe-artifacts":
		return "nico-local-pxe-artifacts"
	}
	return tag
}

func DPFPXEImageInventory(req DPFBuildPXEImagesRequest) ([]cachetypes.ImageSpec, error) {
	arch := strings.TrimPrefix(req.Architecture, "linux/")
	if arch == "" {
		arch = runtime.GOARCH
	}
	keys := []string{"nico-dpf-pxe-builder"}
	if !req.BuilderOnly {
		keys = append(keys, "nico-dpf-pxe-static", "nico-dpf-pxe-artifacts")
	}
	tag := req.Tag
	if tag == "" {
		tag = "0.0.1"
	}
	var specs []cachetypes.ImageSpec
	for _, key := range keys {
		spec := cachetypes.ImageSpec{Key: key, Name: key, Path: pxeImageRepositoryName(key), Tag: pxeImageTag(key, tag), Platform: "linux/" + arch, InputDerived: key != "nico-dpf-pxe-builder"}
		if req.ImageRegistry.Enabled() {
			ref, err := req.ImageRegistry.Resolve(key, spec.Path, spec.Tag)
			if err != nil {
				return nil, err
			}
			if !spec.InputDerived {
				spec.Reference = ref
			}
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

// DPFBuildPXEImages produces container artifacts only. Final installation media is
// added only from supplied exported VM images; no VM is created or booted.
func DPFBuildPXEImages(req DPFBuildPXEImagesRequest) (map[string]string, error) {
	return NewLocalClient().buildDPFPXEImages(req)
}

func (c Client) buildDPFPXEImages(req DPFBuildPXEImagesRequest) (map[string]string, error) {
	if err := ValidateWorkingDirectory(req.WorkingDirectory); err != nil {
		return nil, err
	}
	if req.Registry == "" {
		return nil, fmt.Errorf("DPF PXE images require a staging registry")
	}
	if !req.BuilderOnly && (req.SourcePath == "" || req.ScoutBinaryPath == "" || req.PXEArtifactBaseImage == "") {
		return nil, fmt.Errorf("DPF static PXE requires source_path, scout_binary_path and pxe_artifact_base_image")
	}
	if req.HostVMIPath != "" && req.DPUVMIPath == "" {
		return nil, fmt.Errorf("DPF host VMI requires a DPU VMI")
	}
	if req.Tag == "" {
		req.Tag = "0.0.1"
	}
	specs, err := DPFPXEImageInventory(req)
	if err != nil {
		return nil, err
	}
	if err := c.authenticateBuildRegistry(req.ImageRegistry); err != nil {
		return nil, err
	}
	archive, digest, err := DPFArchive()
	if err != nil {
		return nil, err
	}
	snapshot := path.Join(req.WorkingDirectory, "sources", digest)
	if err := c.stageBuildArchive(snapshot, archive); err != nil {
		return nil, err
	}
	runtimeDir := path.Join(req.WorkingDirectory, "pxe-build", digest)
	vmBinary := req.VMBinaryPath
	if vmBinary == "" && c.local {
		vmBinary = strings.TrimSpace(os.Getenv("VM_BIN"))
		if vmBinary == "" {
			vmBinary = bundledVMBinaryPathForArchitecture(runtime.GOARCH)
		}
	}
	if vmBinary == "" {
		return nil, fmt.Errorf("remote PXE build requires vm_binary_path")
	}
	env, err := DPFImageCacheEnvironment(req.ImageRegistry, req.Tag)
	if err != nil {
		return nil, err
	}
	if req.RegistryInsecure {
		allowHTTPBuildRegistry(env, req.ImageRegistry.Repository)
	}
	for key, value := range map[string]string{
		"VM_BIN": vmBinary, "VM_STATE_DIR": path.Join(req.WorkingDirectory, "state"),
		"DANTE_DPF_SNAPSHOT": snapshot, "DANTE_DPF_RUNTIME": runtimeDir, "DANTE_DPF_SOURCE": path.Join(runtimeDir, "source"),
		"DANTE_DPF_NICO_SOURCE": req.SourcePath, "DANTE_DPF_SCOUT": req.ScoutBinaryPath, "DANTE_DPF_HOST_PXE_IMAGE": req.HostPXEArtifactImage,
		"DANTE_DPF_DPU_VMI": req.DPUVMIPath, "DANTE_DPF_HOST_VMI": req.HostVMIPath, "DANTE_DPF_PXE_BUILDER_ONLY": strconv.FormatBool(req.BuilderOnly),
		"VM_NICO_ENVIRONMENT_FILE":             path.Join(runtimeDir, "environment"),
		"NICO_LOCAL_PXE_BUILDER_IMAGE":         req.Registry + "/nico-dpf-pxe-builder:" + req.Tag,
		"NICO_LOCAL_PXE_ARTIFACT_BASE_IMAGE":   req.PXEArtifactBaseImage,
		"NICO_LOCAL_PXE_STATIC_ARTIFACT_IMAGE": req.Registry + "/nico-dpf-pxe-static:" + req.Tag,
		"NICO_LOCAL_PXE_ARTIFACT_IMAGE":        req.Registry + "/nico-dpf-pxe-artifacts:" + req.Tag,
		"NICO_LOCAL_OCI_APPEND":                path.Join(runtimeDir, "bin/oci-append"), "NICO_LOCAL_INSTALLER_MEDIA": path.Join(runtimeDir, "bin/installer-media"),
		"NICO_LOCAL_INSTALL_IMAGE_METADATA_ROOT": path.Join(runtimeDir, "install-images"), "NICO_LOCAL_DPU_IMAGE_AS_BFB": "true",
	} {
		env[key] = value
	}
	output, err := c.runWithEnv(buildhost.CargoSetup(req.BuildCache)+"bash "+shellQuote(path.Join(snapshot, "dante/build-pxe-images.sh")), env)
	refs := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		if marker, ok := strings.CutPrefix(line, "DANTE_DPF_PXE_IMAGE="); ok {
			key, ref, ok := strings.Cut(marker, " ")
			if ok {
				refs[key] = ref
			}
		}
	}
	if err != nil {
		return refs, err
	}
	if danteexec.DefaultExecMode == "dry-run" {
		for _, spec := range specs {
			if spec.Reference != "" {
				refs[spec.Key] = spec.Reference
			}
		}
		return refs, nil
	}
	if req.ImageRegistry.Enabled() {
		for _, spec := range specs {
			if spec.Key == "nico-dpf-pxe-artifacts" && req.DPUVMIPath == "" {
				continue
			}
			if refs[spec.Key] == "" {
				return refs, fmt.Errorf("DPF PXE build did not publish %s", spec.Key)
			}
		}
	}
	return refs, nil
}
