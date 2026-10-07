// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"

type RuntimeBuildConfig struct {
	WorkingDirectory string            `yaml:"working_directory" path:"true" helptext:"Existing local build-nico-vm-images workspace; runtime must not be activated"`
	ImageRegistry    cachetypes.Config `yaml:"image_registry" helptext:"Published PXE and stock CNI inputs; inherits global image_registry"`
}

type RuntimeBuildResult struct {
	WorkingDirectory    string `yaml:"working_directory"`
	DeploymentStackPath string `yaml:"deployment_stack_path"`
	ReceiptPath         string `yaml:"receipt_path"`
	Complete            bool   `yaml:"complete"`
}
