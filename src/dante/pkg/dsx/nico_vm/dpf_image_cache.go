// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io/fs"
	"os"
	"path"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// DPFBuildSupportImagesRequest selects reusable DPF containers, independently of
// modeled hardware and generated boot artifacts.
type DPFBuildSupportImagesRequest struct {
	WorkingDirectory string
	Registry         string
	Tag              string
	ImageRegistry    cachetypes.Config
}

func DPFSupportImageInventory(req DPFBuildSupportImagesRequest) ([]cachetypes.ImageSpec, error) {
	source, err := fs.Sub(referenceAssets, "assets/reference")
	if err != nil {
		return nil, err
	}
	cniDigest, err := dpfCNIInputDigest(source, adapterAssets)
	if err != nil {
		return nil, err
	}
	bmcTag, err := dpfBMCCacheTag()
	if err != nil {
		return nil, err
	}
	specs := []cachetypes.ImageSpec{
		{Key: "nico-dpf-bmc-mock", Name: "bmc-mock", Path: "bmc-mock", Tag: bmcTag},
		{Key: "nico-dpf-ovs-cni", Name: "nico-local-ovs-cni", Path: "nico-local-ovs-cni", Tag: "0.0.1", Platform: "linux/arm64"},
	}
	for i := range specs {
		// PXE callers pass their generic runtime tag here. The pinned BMC has
		// its own source/patch/recipe identity; explicit registry selections
		// still take precedence in Resolve below.
		if req.Tag != "" && specs[i].Key != "nico-dpf-bmc-mock" {
			specs[i].Tag = req.Tag
		}
		if req.ImageRegistry.Enabled() {
			ref, err := req.ImageRegistry.Resolve(specs[i].Key, specs[i].Path, specs[i].Tag)
			if err != nil {
				return nil, err
			}
			if specs[i].Key == "nico-dpf-ovs-cni" {
				ref = dpfCNIReference(ref, cniDigest)
			}
			specs[i].Reference = ref
		}
	}
	return specs, nil
}

// DPFImageCacheEnvironment carries references, expected BMC provenance and the shell helper;
// authentication stays in the builder's Docker configuration.
func DPFImageCacheEnvironment(config cachetypes.Config, tag string) (map[string]string, error) {
	artifactEnvironment, err := VMArtifactCacheEnvironment(config)
	if err != nil {
		return nil, err
	}
	if !config.Enabled() {
		return artifactEnvironment, nil
	}
	specs, err := DPFSupportImageInventory(DPFBuildSupportImagesRequest{ImageRegistry: config, Tag: tag})
	if err != nil {
		return nil, err
	}
	labels, err := DPFBMCExpectedLabels()
	if err != nil {
		return nil, err
	}
	environment := map[string]string{
		"DANTE_DPF_BMC_SOURCE_REPOSITORY": DefaultBMCSourceRepository,
		"DANTE_DPF_BMC_SOURCE_REVISION":   labels["org.opencontainers.image.revision"],
		"DANTE_DPF_BMC_PATCH_SHA256":      labels["io.dante.bmc.runtime-patch.sha256"],
		"DANTE_DPF_IMAGE_CACHE_HELPERS":   base64.StdEncoding.EncodeToString([]byte(imagecache.ShellHelpers())),
		"DANTE_DPF_BMC_CACHE_IMAGE":       specs[0].Reference,
		"DANTE_DPF_CNI_CACHE_IMAGE":       specs[1].Reference,
	}
	for key, value := range artifactEnvironment {
		environment[key] = value
	}
	for key, variable := range map[string]string{
		"nico-dpf-pxe-builder":   "DANTE_DPF_PXE_BUILDER_CACHE_IMAGE",
		"nico-dpf-pxe-static":    "DANTE_DPF_PXE_STATIC_CACHE_IMAGE",
		"nico-dpf-pxe-artifacts": "DANTE_DPF_PXE_FINAL_CACHE_IMAGE",
	} {
		ref, err := config.Resolve(key, pxeImageRepositoryName(key), pxeImageTag(key, tag))
		if err != nil {
			return nil, err
		}
		environment[variable] = ref
	}
	return environment, nil
}

// DPFBuildSupportImages builds the pinned patched BMC and unchanged vendor OVS CNI.
// It runs on the current Linux build host and never provisions or boots VMs.
func DPFBuildSupportImages(req DPFBuildSupportImagesRequest) ([]string, error) {
	if err := ValidateWorkingDirectory(req.WorkingDirectory); err != nil {
		return nil, err
	}
	if req.Registry == "" {
		return nil, fmt.Errorf("DPF support images require a staging registry prefix")
	}
	if err := imagecache.AuthenticateLocal(req.ImageRegistry); err != nil {
		return nil, err
	}
	archive, digest, err := DPFArchive()
	if err != nil {
		return nil, err
	}
	target := path.Join(req.WorkingDirectory, "sources", digest)
	stage := danteexec.Command("bash", "-c", StageArchiveCommand(target))
	stage.Stdin = bytes.NewReader(archive)
	stage.Stdout = os.Stdout
	stage.Stderr = os.Stderr
	if err = stage.Run(); err != nil {
		return nil, err
	}
	env, err := DPFImageCacheEnvironment(req.ImageRegistry, req.Tag)
	if err != nil {
		return nil, err
	}
	env["DANTE_DPF_SOURCE"] = target
	env["DANTE_DPF_SUPPORT_REGISTRY"] = req.Registry
	script := fmt.Sprintf("set -euo pipefail\nbash %s\n", shellQuote(path.Join(target, "dante/build-support-images.sh")))
	command := danteexec.Command("bash", "-c", script)
	if danteexec.DefaultExecMode != "dry-run" {
		command.Env = os.Environ()
		for k, v := range env {
			command.Env = append(command.Env, k+"="+v)
		}
	}
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err = command.Run(); err != nil {
		return nil, err
	}
	specs, err := DPFSupportImageInventory(req)
	if err != nil {
		return nil, err
	}
	var refs []string
	for _, spec := range specs {
		if spec.Reference != "" {
			refs = append(refs, spec.Reference)
		}
	}
	return refs, nil
}
