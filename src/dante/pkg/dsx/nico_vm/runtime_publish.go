// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func publishVMRuntime(req vmtypes.ImagePublishConfig) (vmtypes.ImagePublishResult, error) {
	result := vmtypes.ImagePublishResult{}
	directory, err := os.MkdirTemp("", "dante-publish-runtime-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(directory)
	for _, name := range []string{"publish-runtime.py", "runtime_artifacts.py"} {
		content, err := adapterAssets.ReadFile("assets/adapter/" + name)
		if err != nil {
			return result, err
		}
		if err = os.WriteFile(filepath.Join(directory, name), content, 0600); err != nil {
			return result, err
		}
	}
	images := []map[string]string{}
	for _, item := range req.Images {
		images = append(images, map[string]string{"image": item.Image, "destination": item.Destination})
	}
	data, err := json.Marshal(map[string]any{"vm_binary_path": req.VMBinaryPath, "state_directory": req.StateDirectory,
		"runtime_directory": req.RuntimeDirectory, "runtime_destination": req.RuntimeDestination, "images": images})
	if err != nil {
		return result, err
	}
	request, report := filepath.Join(directory, "request.json"), filepath.Join(directory, "report.json")
	if err = os.WriteFile(request, data, 0600); err != nil {
		return result, err
	}
	cmd := danteexec.Command("python3", filepath.Join(directory, "publish-runtime.py"), request, report)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err = cmd.Run(); err != nil {
		return result, fmt.Errorf("publish complete NICo VM runtime: %w", err)
	}
	data, err = os.ReadFile(report)
	if err != nil {
		return result, err
	}
	var published struct {
		Complete  bool                               `json:"complete"`
		Artifacts []vmtypes.PublishedRuntimeArtifact `json:"artifacts"`
	}
	if err = json.Unmarshal(data, &published); err != nil {
		return result, err
	}
	if !published.Complete || len(published.Artifacts) == 0 {
		return result, fmt.Errorf("runtime publication did not complete")
	}
	result.Artifacts, result.Complete = published.Artifacts, true
	for _, item := range req.Images {
		result.References = append(result.References, item.Destination)
	}
	return result, nil
}
