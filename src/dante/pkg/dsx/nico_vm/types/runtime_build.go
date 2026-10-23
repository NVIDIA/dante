// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/buildhost"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

type RuntimeBuildConfig struct {
	BuildCache buildhost.Config `yaml:"build_cache" helptext:"Shared Cargo dependency caches and cold-build controls"`

	RegistryInsecure *bool             `yaml:"registry_insecure" default:"false" helptext:"Allow plain HTTP manifest lookup only for the selected image_registry repository host; Docker daemon trust must already be configured"`
	Local            *bool             `yaml:"local" default:"true" helptext:"Run on the DANTE runner; false executes on the configured SSH target with target-local paths"`
	Bundle           BundleConfig      `yaml:"bundle" helptext:"Optionally publish the complete VM artifact bundle after the runtime build"`
	WorkingDirectory string            `yaml:"working_directory" path:"true" helptext:"Existing build-nico-vm-images workspace on the selected build host; runtime must not be activated"`
	ImageRegistry    cachetypes.Config `yaml:"image_registry" helptext:"Published PXE and stock CNI inputs; inherits global image_registry"`
	ArtifactCache    *bool             `yaml:"artifact_cache" default:"false" helptext:"Reuse input-addressed PXE/CNI and vmctl caches; publish missing entries only when image_registry.artifact_publish is true"`
}

type RuntimeBuildResult struct {
	BundleReference     string            `yaml:"bundle_reference,omitempty"`
	WorkingDirectory    string            `yaml:"working_directory"`
	DeploymentStackPath string            `yaml:"deployment_stack_path"`
	ReceiptPath         string            `yaml:"receipt_path"`
	CacheImages         map[string]string `yaml:"cache_images" json:"cache_images,omitempty"`
	Complete            bool              `yaml:"complete"`
}
