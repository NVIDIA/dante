// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_system

type GPUInfo struct {
	DriverVersion string `xml:"driver_version"`
	CUDAVersion   string `xml:"cuda_version"`
	GPUs          []GPU  `xml:"gpu"`
}

type GPU struct {
	Model string `xml:"product_name"`
	VRAM  VRAM   `xml:"fb_memory_usage"`
}

type VRAM struct {
	Total string `xml:"total"`
	Used  string `xml:"used"`
	Free  string `xml:"free"`
}

type CPUInfo struct {
	Model           string
	Architecture    string
	Virtualization  string
	NumCores        string
	MaxFrequencyMHz string
	MinFrequencyMHz string
}

type MemoryInfo struct {
	Total string
	Used  string
	Free  string
}

type Result struct {
	GPUInfo    GPUInfo
	CPUInfo    CPUInfo
	MemoryInfo MemoryInfo
}

type Config struct {
	Skip bool `yaml:"skip"`

	AllowedDriverVersions []string `yaml:"expected_driver_version" default:"535.*,550.*,570.*"`

	Strategies []string `yaml:"strategies" helptext:"A list of strategies to use for validating the host system. Allowed strategies are 'exec', 'node_labels'. This is an advanced setting." default:"node_labels"`

	Exec       ExecConfig       `yaml:"exec"`
	NodeLabels NodeLabelsConfig `yaml:"node_labels"`
}

type ExecConfig struct {
	PodName   string `yaml:"pod_name"`
	Namespace string `yaml:"namespace"`
}

type NodeLabelsConfig struct{}
