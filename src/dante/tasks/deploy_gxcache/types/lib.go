// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_gxcache

type Result struct{}

// Config defines configuration for deploying the gxcache helm chart
// into an existing Kubernetes cluster (BYOC EKS) using the
// byoc-validation workflow.
type Config struct {
	Name      string         `yaml:"name" default:"gxcache" helptext:"Name of the Helm release"`
	Namespace string         `yaml:"namespace" default:"gxcache" helptext:"Namespace to deploy into"`
	Chart     string         `yaml:"chart" default:"nvcf-byoc/gxcache" helptext:"Full chart reference (e.g., nvcf-byoc/gxcache)"`
	Repo      string         `yaml:"repo" default:"https://helm.ngc.nvidia.com/nvidia/nvcf-byoc" helptext:"Helm repository URL"`
	Version   string         `yaml:"version" default:"" helptext:"Optional chart version to pin"`
	WorkDir   string         `yaml:"work_dir" default:"gxcache-workspace" path:"true" helptext:"Scratch directory where helm charts and values will be stored"`
	Values    map[string]any `yaml:"values" default:"" helptext:"Values to pass to helm as --set/--set-json"`

	StorageClass   StorageClassConfig   `yaml:"storage_class" helptext:"Optional: Create a StorageClass before installing the chart"`
	RegistrySecret RegistrySecretConfig `yaml:"registry_secret" helptext:"Create a docker-registry secret for nvcr.io and pass it to Helm"`

	CheckEBSCSIDriver           bool `yaml:"check_ebs_csi_driver" default:"true" helptext:"Check for EBS CSI driver presence and readiness before install"`
	EBSCSIRolloutTimeoutSeconds int  `yaml:"ebs_csi_rollout_timeout_seconds" default:"600" helptext:"Timeout in seconds for EBS CSI driver rollout"`

	NodeSelector map[string]string `yaml:"node_selector" helptext:"Node selector labels for pod scheduling (optional)"`
	Skip         bool              `yaml:"skip" default:"false" helptext:"If true, skip installing the chart"`
}

// StorageClassConfig controls optional creation of a gp2 StorageClass on AWS
type StorageClassConfig struct {
	Enabled bool   `yaml:"enabled" default:"false" helptext:"Enable creation of StorageClass"`
	Name    string `yaml:"name" default:"gp2" helptext:"Name of the StorageClass"`
}

type RegistrySecretConfig struct {
	Enabled  bool   `yaml:"enabled" default:"true" helptext:"Enable creation of registry secret"`
	Name     string `yaml:"name" default:"nvcr-creds" helptext:"Name of the registry secret"`
	Server   string `yaml:"server" default:"nvcr.io" helptext:"Docker registry server URL"`
	Username string `yaml:"username" default:"$oauthtoken" helptext:"Username for docker registry authentication"`
}
