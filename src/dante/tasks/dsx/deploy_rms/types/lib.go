// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_rms

// Config selects the RMS release and remote MicroK8s installation.
type Config struct {
	Skip           *bool  `yaml:"skip" default:"false" helptext:"Skip RMS deployment"`
	Repository     string `yaml:"repository" default:"https://github.com/dsx-ai-factory/nv-rms.git" helptext:"RMS Git repository URL"`
	Revision       string `yaml:"revision" helptext:"RMS commit, branch, or tag to check out"`
	SourcePath     string `yaml:"source_path" helptext:"Absolute clean source checkout path on the MicroK8s host"`
	Namespace      string `yaml:"namespace" default:"rms" helptext:"Kubernetes namespace for RMS"`
	DeploymentName string `yaml:"deployment_name" default:"rms" helptext:"Kubernetes deployment and service name"`
}

type Result struct {
	Executed       bool   `yaml:"executed" json:"executed"`
	Repository     string `yaml:"repository" json:"repository"`
	Revision       string `yaml:"revision" json:"revision"`
	SourcePath     string `yaml:"source_path" json:"source_path"`
	Image          string `yaml:"image" json:"image"`
	Namespace      string `yaml:"namespace" json:"namespace"`
	DeploymentName string `yaml:"deployment_name" json:"deployment_name"`
}
