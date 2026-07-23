// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_ucc

type Result struct{}

// Config defines configuration for deploying the ucc helm chart
// into an existing Kubernetes cluster (BYOC EKS) using the
// byoc-validation workflow.
type Config struct {
	Name           string         `yaml:"name" default:"ucc" helptext:"Name of the Helm release"`
	Namespace      string         `yaml:"namespace" default:"ucc" helptext:"Namespace to deploy into"`
	Chart          string         `yaml:"chart" default:"omniverse/usd-content-cache" helptext:"Full chart reference (e.g., omniverse/usd-content-cache)"`
	Repo           string         `yaml:"repo" default:"https://helm.ngc.nvidia.com/nvidia/omniverse" helptext:"Helm repository URL"`
	Version        string         `yaml:"version" default:"" helptext:"Optional chart version to pin"`
	NGCRegistryKey string         `yaml:"ngc_registry_key" helptext:"NGC registry key to use; falls back to global NGC API key if empty"`
	WorkDir        string         `yaml:"work_dir" default:"ucc-workspace" path:"true" helptext:"Scratch directory where helm charts and values will be stored"`
	Values         map[string]any `yaml:"values" default:"" helptext:"Values to pass to helm as --set/--set-json"`

	StorageClass   StorageClassConfig   `yaml:"storage_class" helptext:"Optional: Create a StorageClass before installing the chart"`
	RegistrySecret RegistrySecretConfig `yaml:"registry_secret" helptext:"Create a docker-registry secret for nvcr.io and pass it to Helm"`

	CheckEBSCSIDriver           bool `yaml:"check_ebs_csi_driver" default:"true" helptext:"Check for EBS CSI driver presence and readiness before install"`
	EBSCSIRolloutTimeoutSeconds int  `yaml:"ebs_csi_rollout_timeout_seconds" default:"600" helptext:"Timeout in seconds for EBS CSI driver rollout"`

	Skip bool `yaml:"skip" default:"false" helptext:"If true, skip installing the chart"`
}

// StorageClassConfig controls optional creation of a gp2 StorageClass on AWS
type StorageClassConfig struct {
	Enabled bool   `yaml:"enabled" default:"false" helptext:"Enable creation of StorageClass"`
	Name    string `yaml:"name" default:"gp3" helptext:"Name of the StorageClass"`
}

type RegistrySecretConfig struct {
	Enabled  bool   `yaml:"enabled" default:"true" helptext:"Enable creation of registry secret"`
	Name     string `yaml:"name" default:"nvcr-creds" helptext:"Name of the registry secret"`
	Server   string `yaml:"server" default:"nvcr.io" helptext:"Docker registry server URL"`
	Username string `yaml:"username" default:"$oauthtoken" helptext:"Username for docker registry authentication"`
}
