// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_gpu_operator

type MIGInventoryResource struct {
	Name     string `yaml:"name"`
	Quantity string `yaml:"quantity"`
}

type MIGInventory struct {
	NodeName          string                 `yaml:"node_name"`
	PodName           string                 `yaml:"pod_name,omitempty"`
	AppliedProfile    string                 `yaml:"applied_profile,omitempty"`
	MIGStrategy       string                 `yaml:"mig_strategy,omitempty"`
	GraphicsSupported bool                   `yaml:"graphics_supported"`
	Resources         []MIGInventoryResource `yaml:"resources,omitempty"`
	NvidiaSMIOutput   string                 `yaml:"nvidia_smi_output,omitempty"`
}

type Result struct {
	MIGInventory []MIGInventory `yaml:"mig_inventory,omitempty"`
}

// Config defines configuration for deploying the NVIDIA GPU Operator via Helm
// into an existing Kubernetes cluster.
type Config struct {
	Name      string         `yaml:"name" default:"gpu-operator" helptext:"Name of the Helm release"`
	Namespace string         `yaml:"namespace" default:"gpu-operator" helptext:"Namespace to deploy into"`
	Chart     string         `yaml:"chart" default:"nvidia/gpu-operator" helptext:"Full chart reference (e.g., nvidia/gpu-operator)"`
	Repo      string         `yaml:"repo" default:"https://helm.ngc.nvidia.com/nvidia" helptext:"Helm repository URL"`
	Version   string         `yaml:"version" default:"" helptext:"Optional chart version to pin (e.g., v25.3.1)"`
	WorkDir   string         `yaml:"work_dir" default:"gpu-operator-workspace" path:"true" helptext:"Scratch directory where helm charts and values will be stored"`
	Values    map[string]any `yaml:"values" default:"" helptext:"Values to pass to helm as overrides"`

	RegistrySecret RegistrySecretConfig `yaml:"registry_secret" helptext:"Create a docker-registry secret for nvcr.io (optional)"`

	// MIG configures the NVIDIA GPU Operator for MIG on EKS when node pools use mig_enabled (see deploy-k8s.eks.node_group).
	MIG MIGConfig `yaml:"mig" helptext:"MIG support: enabled, driver_version, and per node_group keys (type + profiles)"`

	Skip bool `yaml:"skip" default:"false" helptext:"If true, skip installing the chart"`
}

type RegistrySecretConfig struct {
	Enabled  bool   `yaml:"enabled" default:"true" helptext:"Enable creation of registry secret"`
	Name     string `yaml:"name" default:"nvcr-creds" helptext:"Name of the registry secret"`
	Server   string `yaml:"server" default:"nvcr.io" helptext:"Docker registry server URL"`
	Username string `yaml:"username" default:"$oauthtoken" helptext:"Username for docker registry authentication"`
}
