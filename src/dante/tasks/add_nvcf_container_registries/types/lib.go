// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package add_nvcf_container_registries

// Config contains configuration for adding NVCF container registries
type Config struct {
	ContainerRegistries []ContainerRegistry `yaml:"container_registries" helptext:"List of container registries to add if not already present"`
	Skip                bool                `yaml:"skip" default:"false" helptext:"Skip this task entirely"`
}

// ContainerRegistry represents a container registry to add to NVCF
type ContainerRegistry struct {
	Name     string `yaml:"name" helptext:"Display name for the container registry"`
	URL      string `yaml:"url" helptext:"URL of the container registry (e.g. nvcr.io, docker.io)"`
	Username string `yaml:"username" helptext:"Username for authenticating to the container registry"`
	Password string `yaml:"password" helptext:"Password or token for authenticating to the container registry"`
}

// Result contains outputs from the add_nvcf_container_registries task
type Result struct {
	AddedRegistries    []string `helptext:"List of registry URLs that were newly added"`
	ExistingRegistries []string `helptext:"List of registry URLs that already existed"`
}
