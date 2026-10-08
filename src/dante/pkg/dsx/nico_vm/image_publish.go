// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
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
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return result, fmt.Errorf("publish %s: %w", image.Image, err)
		}
		result.References = append(result.References, image.Destination)
	}
	result.Complete = true
	return result, nil
}
