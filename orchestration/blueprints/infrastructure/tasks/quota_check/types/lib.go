// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package quota_check

type Result struct {
}

type EKSConfig struct {
	InstanceType string `yaml:"instance_type" default:"g5.4xlarge"`
}

type AKSConfig struct {
	InstanceType string `yaml:"instance_type" default:"Standard_NV36ads_A10_v5"`
}

type Config struct {
	Skip     bool      `yaml:"skip" default:"false"`
	EKS      EKSConfig `yaml:"eks"`
	AKS      AKSConfig `yaml:"aks"`
	GPUNodes int       `yaml:"gpu_nodes" default:"1"`
}
