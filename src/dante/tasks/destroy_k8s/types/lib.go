// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_k8s

type Result struct {
}

type AKSConfig struct {
	ResourceGroup  string `yaml:"resource_group_name" helptext:"The Azure Resource Group to destroy the base AKS from"`
	SubscriptionID string `yaml:"subscription_id" helptext:"The Azure Subscription ID to destroy the base AKS from"`
	TenantID       string `yaml:"tenant_id" helptext:"The Azure Tenant ID to destroy the base AKS from"`
	ClientID       string `yaml:"client_id" helptext:"The Azure Client ID to destroy the base AKS from"`
	ClientSecret   string `yaml:"client_secret" helptext:"The Azure Client Secret to destroy the base AKS from"`
	ClusterName    string `yaml:"cluster_name" helptext:"The name of the AKS cluster to destroy"`
}

type EKSConfig struct {
	OmniverseStack    string   `yaml:"omniverse_stack" default:"" helptext:"Optional override for the EKS Terraform module stack (defaults to deploy-k8s.eks.omniverse_stack)"`
	UseLBM            bool     `yaml:"use_lbm" default:"false"`
	BaseDomain        string   `yaml:"base_domain"`
	AvailabilityZones []string `yaml:"availability_zones" helptext:"List of availability zones to use for the cluster"`
	NodeAMIId         string   `yaml:"node_ami_id" helptext:"AMI ID for EKS nodes. If empty, uses latest EKS-optimized AMI for the region"`

	// Optional instance type overrides for BYOC module
	ComputeInstanceType string `yaml:"compute_instance_type" helptext:"Override instance type for the 'compute' node pool"`
	GPUInstanceType     string `yaml:"gpu_instance_type" helptext:"Override instance type for the 'gpu' node pool"`
}

type Config struct {
	AKS                           AKSConfig `yaml:"aks"`
	EKS                           EKSConfig `yaml:"eks"`
	ClusterName                   string    `yaml:"cluster_name" default:"" helptext:"The cluster to destroy, by name. Must be in EKS.region"`
	Skip                          bool      `yaml:"skip" default:"false"`
	EscapeHatchClearKubeFromState *bool     `yaml:"escape_hatch_clear_kube_from_state" default:"false" helptext:"If true, removes all kubernetes resources from terraform state before destroying (escape hatch for stuck kubernetes resources)"`
}
