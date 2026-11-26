// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_containercache

type Result struct{}

// Config defines configuration for deploying the container cache helm chart
// into an existing Kubernetes cluster using the byoc-validation workflow.
type Config struct {
	Name         string         `yaml:"name" default:"containercache" helptext:"Name of the Helm release"`
	Namespace    string         `yaml:"namespace" default:"container-caching" helptext:"Namespace to deploy into"`
	Chart        string         `yaml:"chart" default:"nvcf-byoc/nvcf-container-cache" helptext:"Full chart reference"`
	Repo         string         `yaml:"repo" default:"https://helm.ngc.nvidia.com/nvidia/nvcf-byoc" helptext:"Helm repository URL"`
	Version      string         `yaml:"version" default:"0.22.0" helptext:"Optional chart version to pin"`
	WorkDir      string         `yaml:"work_dir" default:"containercache-workspace" path:"true" helptext:"Scratch directory where helm charts and values will be stored"`
	ReplicaCount int            `yaml:"replica_count" default:"1" helptext:"Number of replicas for the containercache deployment"`
	Values       map[string]any `yaml:"values" default:"" helptext:"Values to pass to helm as --set/--set-json"`

	StorageClass   StorageClassConfig   `yaml:"storage_class" helptext:"Optional: Create a StorageClass before installing the chart"`
	RegistrySecret RegistrySecretConfig `yaml:"registry_secret" helptext:"Create a docker-registry secret for nvcr.io and pass it to Helm"`

	CheckEBSCSIDriver           bool `yaml:"check_ebs_csi_driver" default:"true" helptext:"Check for EBS CSI driver presence and readiness before install"`
	EBSCSIRolloutTimeoutSeconds int  `yaml:"ebs_csi_rollout_timeout_seconds" default:"600" helptext:"Timeout in seconds for EBS CSI driver rollout"`

	Skip bool `yaml:"skip" default:"false" helptext:"If true, skip installing the chart"`
}

// StorageClassConfig controls optional creation of a StorageClass on AWS
type StorageClassConfig struct {
	Enabled bool   `yaml:"enabled" default:"false" helptext:"Enable creation of StorageClass"`
	Name    string `yaml:"name" default:"gp2" helptext:"Name of the StorageClass"`
	Type    string `yaml:"type" default:"gp2" helptext:"Type of the StorageClass (e.g., gp2, gp3)"`
}

type RegistrySecretConfig struct {
	Enabled  bool   `yaml:"enabled" default:"true" helptext:"Enable creation of registry secret"`
	Name     string `yaml:"name" default:"ngc-container-pull" helptext:"Name of the registry secret"`
	Server   string `yaml:"server" default:"nvcr.io" helptext:"Docker registry server URL"`
	Username string `yaml:"username" default:"$oauthtoken" helptext:"Username for docker registry authentication"`
}
