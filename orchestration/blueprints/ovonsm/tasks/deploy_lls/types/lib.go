// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_lls

// SecretsConfig contains configuration for creating image pull secrets
type SecretsConfig struct {
	Create   bool   `yaml:"create" default:"true" helptext:"Whether to create the image pull secret"`
	Name     string `yaml:"name" default:"ngc-registry" helptext:"Name of the image pull secret"`
	Username string `yaml:"username" default:"$oauthtoken" helptext:"Registry username"`
	Password string `yaml:"password" helptext:"Registry password/token"`
}

// UtilsContainerConfig contains configuration for utility containers (curl, kubectl, etc.)
type UtilsContainerConfig struct {
	RegistryHost       string        `yaml:"registry_host" default:"nvcr.io" helptext:"Container registry hostname for utility images"`
	RegistryRepository string        `yaml:"registry_repository" default:"" helptext:"Base repository path for utility images"`
	Secrets            SecretsConfig `yaml:"secrets" helptext:"Configuration for image pull secrets used by utility containers"`
}

// HelmConfig configures Helm deployment.
type HelmConfig struct {
	Name      string         `yaml:"name" default:"vm-operator" helptext:"Name of the Helm release"`
	Version   string         `yaml:"version" default:"1.0.0" helptext:"Version of the LLS to deploy"`
	Namespace string         `yaml:"namespace" default:"rp-vm-operator" helptext:"Namespace to deploy into"`
	Chart     string         `yaml:"chart" default:"aws-generic-vm-operator" helptext:"Chart to deploy"`
	Repo      string         `yaml:"repo" default:"https://helm.ngc.nvidia.com/nvidia" helptext:"Helm repository URL"`
	Values    map[string]any `yaml:"values" default:"" helptext:"Values to pass to helm as --set/--set-json"`
}

type SelfHostedConfig struct {
	Enabled         bool     `yaml:"enabled" default:"false" helptext:"Set to true for self-managed (self-hosted) LLS deployments"`
	RPCRegistryName string   `yaml:"rpc_registry_name" helptext:"ECR registry name for RPC images (required when enabled). Example: 123456789012.dkr.ecr.us-west-2.amazonaws.com"`
	NLBArns         []string `yaml:"nlb_arns" helptext:"List of AWS Network Load Balancer ARNs to pass to the LLS operator"`
}

// EIPDetail represents an Elastic IP allocation for RPVM
type EIPDetail struct {
	PublicIP     string `yaml:"public_ip" helptext:"The public IP address of the Elastic IP"`
	AllocationID string `yaml:"allocation_id" helptext:"The AWS allocation ID for the Elastic IP"`
}

// SubnetWithAZ represents a subnet with its availability zone
type SubnetWithAZ struct {
	SubnetID         string `yaml:"subnet_id" helptext:"The subnet ID"`
	AvailabilityZone string `yaml:"availability_zone" helptext:"The availability zone of the subnet"`
}

// RPContainerConfig holds configuration for RP Container deployment
type RPContainerConfig struct {
	Image string `yaml:"image" helptext:"Container image repository (e.g. nvcr.io/org/udprouter)"`
	Tag   string `yaml:"tag" helptext:"Container image tag"`

	// Custom command/entrypoint override (optional)
	// Use this to run a different binary (e.g., the dante container with embedded udprouter)
	Command []string `yaml:"command" helptext:"Custom container command/entrypoint (e.g. ['/udprouter/udprouter'])"`
	Args    []string `yaml:"args" helptext:"Custom container arguments"`

	// On-prem configuration (generic-k8s, microk8s)
	PublicIPs          []string          `yaml:"public_ips" helptext:"List of public IP addresses for on-prem deployments (no AWS EIP allocation needed)"`
	ServiceAnnotations map[string]string `yaml:"service_annotations" helptext:"Annotations to add to LoadBalancer services (e.g. metallb.io/loadBalancerIPs for MetalLB)"`

	// AWS-specific configuration (eks, nvcf-byoc)
	VpcID                string         `yaml:"vpc_id" helptext:"VPC ID for AWS RP container deployment"`
	PublicSubnetIDs      []string       `yaml:"public_subnet_ids" helptext:"List of public subnet IDs for AWS deployment"`
	PublicSubnetsWithAZs []SubnetWithAZ `yaml:"public_subnets_with_azs" helptext:"List of public subnets with their availability zones for AWS deployment"`
	RPVMEIPDetails       []EIPDetail    `yaml:"rpvm_eip_details" helptext:"List of Elastic IP details for AWS RPVM instances"`

	// Common configuration
	ValuesOverride         map[string]any `yaml:"values_override" helptext:"Override values for the rp-container Helm chart (merged with defaults)"`
	SBSConfigOverride      map[string]any `yaml:"sbs_config_override" helptext:"Override values for the SBS ncp-prod.json config (deep-merged with defaults)"`
	LoadBalancerLabelKey   string         `yaml:"load_balancer_label_key" default:"component" helptext:"Label key used to find LoadBalancer services to wait for"`
	LoadBalancerLabelValue string         `yaml:"load_balancer_label_value" default:"rproxy-public" helptext:"Label value used to find LoadBalancer services to wait for"`
}

// StreamingProxyConfig holds configuration for the gdn-streaming streaming proxy deployment (non-RP container path)
type StreamingProxyConfig struct {
	ImageRepository string `yaml:"image_repository" default:"" helptext:"Container image repository for the streaming proxy"`
	ImageTag        string `yaml:"image_tag" default:"2.0.0" helptext:"Container image tag for the streaming proxy"`
	LBServiceName   string `yaml:"lb_service_name" helptext:"Name of the external LoadBalancer service (auto-derived from helm release name if empty)"`
	LBPort          string `yaml:"lb_port" default:"5004" helptext:"Load balancer port passed to the streaming proxy container as LB_PORT"`
	UseRemoteChart  *bool  `yaml:"use_remote_chart" default:"false" helptext:"If true, pulls the chart from NGC instead of using the Dante embedded chart. This might not work, as Dante relies on additional chart features like imagePullSecrets and ingress node tolerations."`
}

type Config struct {
	ClusterName string `yaml:"cluster_name" helptext:"Name of the cluster to deploy the LLS into"`

	Helm                HelmConfig           `yaml:"helm" helptext:"Helm configuration for deploying the LLS"`
	IAMRoleARN          string               `yaml:"iam_role_arn" helptext:"ARN of the IAM role to use"`
	NGCRegistryKey      string               `yaml:"ngc_registry_key" helptext:"NGC registry key to use"`
	RegistryName        string               `yaml:"registry_name" default:"" helptext:"Registry name for LLS images"`
	WorkDir             string               `yaml:"work_dir" default:"./lls" path:"true" helptext:"Local working directory where the chart is pulled and values.yaml is written"`
	SelfHosted          SelfHostedConfig     `yaml:"self_hosted" helptext:"Configuration for self-hosted (self-managed) LLS deployments"`
	NodeSelector        map[string]string    `yaml:"node_selector" helptext:"Node selector labels for pod scheduling (optional)"`
	HACK_LocalHelmChart string               `yaml:"hack_local_helm_chart" path:"true" helptext:"HACK: Path to local helm chart directory to use instead of pulling from repository"`
	UtilsContainer      UtilsContainerConfig `yaml:"utils_container" helptext:"Configuration for utility containers used in the deployment (e.g., for running kubectl/curl commands in-cluster)"`

	UseRPContainer *bool                `yaml:"use_rp_container" default:"false" helptext:"Use the local RP container chart with values from deploy-k8s results"`
	RPContainer    RPContainerConfig    `yaml:"rp_container" helptext:"Configuration for RP Container deployment (alternative to using deploy-k8s results)"`
	StreamingProxy StreamingProxyConfig `yaml:"streaming_proxy" helptext:"Configuration for the gdn-streaming streaming proxy deployment (used when use_rp_container is false)"`
	SkipWait       *bool                `yaml:"skip_wait" default:"false" helptext:"If true, skip waiting for VM operator resources, security groups, and resource discovery. Useful for RP Container deployments that don't create traditional VM resources"`
}

type Result struct {
}
