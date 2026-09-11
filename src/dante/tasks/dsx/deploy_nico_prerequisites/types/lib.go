// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_prerequisites

// Config controls the upstream NICo prerequisites-only installer path.
type Config struct {
	Skip          *bool             `yaml:"skip" default:"false" helptext:"If true, skip NICo prerequisite deployment"`
	Manage        *bool             `yaml:"manage" default:"true" helptext:"If false, treat prerequisites as DSX-managed and record reuse without changing them"`
	DPFEnabled    *bool             `yaml:"dpf_enabled" default:"false" helptext:"Install the DPF operator and prerequisites before deploying DPF-enabled Core"`
	DPUInterface  string            `yaml:"dpf_dpu_interface" helptext:"Control-plane network interface where DPF keepalived configures the DPU cluster VIP"`
	DPUClusterVIP string            `yaml:"dpf_dpu_cluster_vip" helptext:"Virtual IP used by DPUs to reach the NICo control plane"`
	SourcePath    string            `yaml:"source_path" path:"true" helptext:"Path to the unified NVIDIA infra-controller checkout; may come from configure-nico"`
	Environment   map[string]string `yaml:"environment" helptext:"Non-secret environment overrides passed to the upstream prerequisites installer"`
	ExtraArgs     []string          `yaml:"extra_args" helptext:"Additional supported arguments passed to helm-prereqs/setup.sh"`
}

// Result describes whether DANTE managed or reused the prerequisite stack.
type Result struct {
	SourcePath string `yaml:"source_path"`
	Managed    bool   `yaml:"managed"`
}
