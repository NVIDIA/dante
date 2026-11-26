// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package get_kube_config

type Result struct {
	KubeConfig    string `yaml:"kube_config" helptext:"The path to the kubeconfig file"`
	ClusterName   string `yaml:"cluster_name" helptext:"The name of the cluster"`
	ClusterExists bool   `yaml:"cluster_exists" helptext:"Indicates if the cluster exists"`
}

type EKSConfig struct {
	OmniverseStack string `yaml:"omniverse_stack" default:"ovonsm" helptext:"Terraform module stack name"`
	UseLBM         bool   `yaml:"use_lbm" default:"false"`
	BaseDomain     string `yaml:"base_domain"`
}

type AKSConfig struct {
	ResourceGroup  string `yaml:"resource_group_name" helptext:"The Azure Resource Group to deploy the AKS cluster in"`
	BaseDomain     string `yaml:"base_domain"`
	SubscriptionID string `yaml:"subscription_id" helptext:"The Azure Subscription ID to deploy the AKS cluster in"`
	TenantID       string `yaml:"tenant_id" helptext:"The Azure Tenant ID to deploy the AKS cluster in"`
	ClientID       string `yaml:"client_id" helptext:"The Azure Client ID to deploy the AKS cluster in"`
	ClientSecret   string `yaml:"client_secret" helptext:"The Azure Client Secret to deploy the AKS cluster in"`
	ClusterName    string `yaml:"cluster_name" helptext:"The name of the AKS cluster to deploy"`
}

type Config struct {
	ClusterName          string    `yaml:"cluster_name" default:"" helptext:"Name of the cluster"`
	GPUNodes             int       `yaml:"gpu_nodes" default:"1" helptext:"Number of GPU nodes"`
	OutputKubeConfigPath string    `yaml:"output_kubeconfig" default:"kubeconfig.yaml" path:"true" helptext:"Path to save the kubeconfig file"`
	ResourceOwnerEmail   string    `yaml:"resource_owner_email" helptext:"Email address of the resource owner"`
	SkipApply            bool      `yaml:"skip_apply" helptext:"If true, skips just the apply step. Run at your own risk."`
	Skip                 bool      `yaml:"skip" default:"false" helptext:"If true, skip this task"`
	EKS                  EKSConfig `yaml:"eks" helptext:"EKS-specific configuration"`
	AKS                  AKSConfig `yaml:"aks" helptext:"AKS-specific configuration"`
}
