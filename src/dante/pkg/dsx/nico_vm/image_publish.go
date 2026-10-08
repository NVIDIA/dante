// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"bytes"
	"encoding/json"
	"fmt"
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"os"
	"regexp"
	"strings"
)

// PublishVMImages publishes existing disks through vm's OCI client. Existing
// destination tags are never replaced with different content.
func PublishVMImages(req vmtypes.ImagePublishConfig) (vmtypes.ImagePublishResult, error) {
	result := vmtypes.ImagePublishResult{}
	if err := ValidateWorkingDirectory(req.StateDirectory); err != nil {
		return result, err
	}
	if req.VMBinaryPath == "" {
		return result, fmt.Errorf("vm_binary_path is required")
	}
	if err := ValidatePath("vm_binary_path", req.VMBinaryPath); err != nil {
		return result, err
	}
	if len(req.Images) == 0 {
		return result, fmt.Errorf("images must not be empty")
	}
	tagged := regexp.MustCompile(`^[a-z0-9][a-z0-9.:-]*/[a-z0-9][a-z0-9._/-]*:[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	seen := map[string]bool{}
	for _, image := range req.Images {
		if image.Image == "" || strings.HasPrefix(image.Image, "-") || !tagged.MatchString(image.Destination) || seen[image.Destination] {
			return result, fmt.Errorf("each image needs a local name and unique tagged registry destination")
		}
		seen[image.Destination] = true
	}
	if (req.RuntimeDirectory == "") != (req.RuntimeDestination == "") {
		return result, fmt.Errorf("runtime_directory and runtime_destination must be configured together")
	}
	if req.RuntimeDirectory != "" {
		if err := ValidateWorkingDirectory(req.RuntimeDirectory); err != nil {
			return result, err
		}
		if !tagged.MatchString(req.RuntimeDestination) || seen[req.RuntimeDestination] {
			return result, fmt.Errorf("runtime_destination must be a distinct tagged OCI reference")
		}
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return result, danteexec.RecordActionEvent("publish VM images", map[string]any{"state_directory": req.StateDirectory, "images": req.Images})
	}
	if req.RuntimeDirectory != "" {
		return publishVMRuntime(req)
	}
	for _, image := range req.Images {
		cmd := danteexec.Command(req.VMBinaryPath, "--state-dir", req.StateDirectory, "image", "push", image.Image, image.Destination)
		var output bytes.Buffer
		cmd.Stdout, cmd.Stderr = &output, os.Stderr
		if err := cmd.Run(); err != nil {
			return result, fmt.Errorf("publish %s: %w", image.Image, err)
		}
		digest := strings.TrimSpace(output.String())
		if !vmPublicationDigest.MatchString(digest) {
			return result, fmt.Errorf("publish %s returned no immutable manifest digest", image.Image)
		}
		pinned := image.Destination[:strings.LastIndex(image.Destination, ":")] + "@" + digest
		cmd = danteexec.Command(req.VMBinaryPath, "--state-dir", req.StateDirectory, "image", "inspect", pinned)
		output.Reset()
		cmd.Stdout, cmd.Stderr = &output, os.Stderr
		if err := cmd.Run(); err != nil {
			return result, fmt.Errorf("verify published %s: %w", image.Image, err)
		}
		var metadata struct {
			VMHash         string          `json:"vm_hash"`
			ManifestDigest string          `json:"manifest_digest"`
			Arch           string          `json:"arch"`
			BuildInput     json.RawMessage `json:"build_input"`
		}
		if err := json.Unmarshal(output.Bytes(), &metadata); err != nil {
			return result, fmt.Errorf("decode published %s: %w", image.Image, err)
		}
		architecture := map[string]string{"aarch64": "arm64", "arm64": "arm64", "x86_64": "amd64", "amd64": "amd64"}[metadata.Arch]
		if metadata.ManifestDigest != digest || !vmPublicationDigest.MatchString(metadata.VMHash) || architecture == "" {
			return result, fmt.Errorf("published %s has inconsistent manifest identity or architecture", image.Image)
		}
		result.Images = append(result.Images, vmtypes.PublishedVMImage{Image: image.Image, Reference: image.Destination,
			Digest: digest, VMHash: metadata.VMHash, Architecture: architecture, BuildInput: metadata.BuildInput})
		result.References = append(result.References, image.Destination)
	}
	result.Complete = true
	return result, nil
}

var vmPublicationDigest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
