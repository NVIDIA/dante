// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvcf_container_registries

// Config contains configuration for removing NVCF container registries.
type Config struct {
	ContainerRegistries []ContainerRegistry `yaml:"container_registries" helptext:"List of container registries to ensure are not present"`
	Skip                bool                `yaml:"skip" default:"false" helptext:"Skip this task entirely"`
}

// ContainerRegistry identifies a container registry target.
type ContainerRegistry struct {
	Name string `yaml:"name" helptext:"Display name for the container registry in logs"`
	URL  string `yaml:"url" helptext:"URL/hostname of the container registry (for example nvcr.io)"`
}

// Result contains outputs from destroy_nvcf_container_registries.
type Result struct {
	RemovedRegistries []string `helptext:"List of registry URLs that were removed"`
	MissingRegistries []string `helptext:"List of registry URLs that were already absent"`
}
