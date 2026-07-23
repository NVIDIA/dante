// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_k8s

type Result struct {
	TotalvCPU       float64
	TotalMemoryGigs float64
	TotalGPUs       float64

	MetalLBIPSpace string
}

// Config defines how to validate the cluster for the selected workflow environment.
// E.g. - if we are looking at a microk8s-based installation of OVAS,
// we'll validate the end state based on that environment's requirements.
type Config struct {
	KubeConfig string `yaml:"kube_config" default:"~/.kube/config"`
	Skip       bool   `yaml:"skip" default:"false"`

	ValidateSystemNodeGroup ValidateNodeGroupConfig    `yaml:"validate_system_node_group"`
	ValidateGPUNodeGroup    ValidateGPUNodeGroupConfig `yaml:"validate_gpu_node_group"`
	ValidateNvidiaGPUs      ValidateNvidiaGPUsConfig   `yaml:"validate_nvidia_gpus"`
	ValidateCPUs            ValidateCPUsConfig         `yaml:"validate_cpus"`
	ValidateMemory          ValidateMemoryConfig       `yaml:"validate_memory"`
}

type ValidateNodeGroupConfig struct {
	LabelSelector string `yaml:"label_selector" default:"NodeGroup=system"`
	Skip          bool   `yaml:"skip" default:"false"`
}

type ValidateGPUNodeGroupConfig struct {
	LabelSelector string `yaml:"label_selector" default:"NodeGroup=gpu"`
	Skip          bool   `yaml:"skip" default:"false"`
}

type ValidateNvidiaGPUsConfig struct {
	MinimumGPUsPerNode int  `yaml:"minimum_gpus_per_node" default:"1"`
	Skip               bool `yaml:"skip" default:"false"`
}

type ValidateCPUsConfig struct {
	MinimumCPUsPerNode int  `yaml:"minimum_cpus_per_node" default:"8"`
	Skip               bool `yaml:"skip" default:"false"`
}

type ValidateMemoryConfig struct {
	MinimumMemoryGigsPerNode int  `yaml:"minimum_memory_gigs_per_node" default:"16"`
	Skip                     bool `yaml:"skip" default:"false"`
}
