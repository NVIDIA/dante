// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_rms

// Config selects the RMS MicroK8s resources to remove.
type Config struct {
	Skip           *bool  `yaml:"skip" default:"false" helptext:"Skip RMS deployment cleanup"`
	Namespace      string `yaml:"namespace" default:"rms" helptext:"Kubernetes namespace containing RMS"`
	DeploymentName string `yaml:"deployment_name" default:"rms" helptext:"RMS Deployment, Service, and ConfigMap name"`
}

// Result records RMS deployment cleanup.
type Result struct {
	Executed       bool   `yaml:"executed" json:"executed"`
	Destroyed      bool   `yaml:"destroyed" json:"destroyed"`
	Namespace      string `yaml:"namespace" json:"namespace"`
	DeploymentName string `yaml:"deployment_name" json:"deployment_name"`
}
