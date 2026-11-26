// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_k8s

type RPVMEIPDetail struct {
	AllocationID string            `json:"allocation_id" helptext:"EIP allocation ID"`
	PublicIP     string            `json:"public_ip" helptext:"Public IP address"`
	Index        int               `json:"index" helptext:"Index of the EIP (1-based)"`
	Tags         map[string]string `json:"tags" helptext:"Tags associated with the EIP"`
}

type SubnetWithAZ struct {
	SubnetID         string `json:"subnet_id" helptext:"Subnet ID"`
	AvailabilityZone string `json:"availability_zone" helptext:"Availability zone of the subnet"`
	CIDRBlock        string `json:"cidr_block" helptext:"CIDR block of the subnet"`
}

type EKSResults struct {
	// This is the ARN that should be passed to the
	// external-dns operator used by application deployments.
	ExternalDNSRoleARN string
	CertificateARN     string

	Region     string
	NodeGroups map[string]NodeGroup

	// LBM Helpers, only set if UseLBM is true
	LBMRoleARN string

	// IRSA role for LLS VM operator.
	GVORoleARN string

	// ARN of the LLS Network Load Balancer (if enabled)
	LLSNLBArn string

	// ARN of the LLS UDP target group (if enabled)
	LLSTargetGroupArn string

	// ARN of the IAM role for AWS Load Balancer Controller
	LoadBalancerControllerRoleARN string

	// RPVM EIP details (list of EIP details with allocation_id, public_ip, index, tags)
	RPVMEIPDetails []RPVMEIPDetail

	// RPVM EIP allocation IDs
	RPVMEIPAllocationIDs []string

	// RPVM EIP public IPs
	RPVMEIPPublicIPs []string

	// VPC and Subnet IDs
	VpcID                 string
	PublicSubnetIDs       []string
	PrivateSubnetIDs      []string
	PublicSubnetsWithAZs  []SubnetWithAZ
	PrivateSubnetsWithAZs []SubnetWithAZ

	// Storage service IAM roles (for IRSA-based S3 access)
	StorageBaseRoleARN                  string
	StorageAccessRoleARN                string
	StorageAccessRoleMaxSessionDuration int
	StorageExternalID                   string

	// Notification infrastructure (SQS queue for storage events)
	NotificationsSQSQueueURL  string
	NotificationsSQSQueueARN  string
	NotificationsSQSQueueName string
	NotificationsS3BucketName string
	NotificationsS3BucketARN  string

	// MIG Configuration
	MIGEnabled            *bool  `json:"mig_enabled" helptext:"Whether MIG is enabled"`
	MIGPoolName           string `json:"mig_pool_name" helptext:"Name of the MIG node pool"`
	MIGInstanceType       string `json:"mig_instance_type" helptext:"EC2 instance type for MIG nodes"`
	MIGGPUInstanceProfile string `json:"mig_gpu_instance_profile" helptext:"MIG GPU instance profile"`
	MIGStrategy           string `json:"mig_strategy" helptext:"MIG strategy: 'single' or 'mixed'"`
	MIGDriverVersion      string `json:"mig_driver_version" helptext:"NVIDIA driver version for MIG support"`
}
type AKSResults struct {
	// Resolved node pools (after defaults and MIG label augmentation)
	NodeGroups map[string]NodeGroup

	// Azure Resource Group containing the AKS cluster
	ResourceGroup string
	// Azure Managed Identity used for authentication
	ManagedIdentity string
	// Certificate ID in Azure Key Vault
	CertificateID string
	// Azure Region where the cluster is deployed
	Location string
	// External DNS Client ID
	ExternalDNSClientID string
	// Azure Subscription ID
	SubscriptionID string
	// Azure Tenant ID
	TenantID string
	// Azure Client ID
	ClientID string
	// Azure Client Secret
	ClientSecret string
	// MIG Configuration
	MIGEnabled            *bool  `json:"mig_enabled" helptext:"Whether MIG is enabled"`
	MIGPoolName           string `json:"mig_pool_name" helptext:"Name of the MIG node pool"`
	MIGVMSize             string `json:"mig_vm_size" helptext:"VM size for MIG nodes"`
	MIGGPUInstanceProfile string `json:"mig_gpu_instance_profile" helptext:"MIG GPU instance profile"`
	MIGStrategy           string `json:"mig_strategy" helptext:"MIG strategy: 'single' or 'mixed'"`
	MIGDriverVersion      string `json:"mig_driver_version" helptext:"NVIDIA driver version for MIG support"`
}

// MIGEnabledValue is true when MIG is enabled in the EKS cluster result. Nil is treated as false.
func (e EKSResults) MIGEnabledValue() bool {
	return e.MIGEnabled != nil && *e.MIGEnabled
}

// MIGEnabledValue is true when MIG is enabled in the AKS cluster result. Nil is treated as false.
func (a AKSResults) MIGEnabledValue() bool {
	return a.MIGEnabled != nil && *a.MIGEnabled
}

type TLSResults struct {
	CertFilename string
	KeyFilename  string
	SecretName   string
}

type Result struct {
	ClusterName string

	TLS TLSResults
	EKS EKSResults
	AKS AKSResults
}

type TLSType string

const (
	TLSTypeLiteral    = "literal"
	TLSTypeSelfSigned = "self-signed"
)

type TLSConfig struct {
	Enabled    bool     `yaml:"enabled" default:"false" helptext:"Enable TLS configuration"`
	SecretName string   `yaml:"secret_name" default:"sessions-tls-secret" helptext:"Name of the TLS secret"`
	DNSNames   []string `yaml:"dns_names" default:"localhost" helptext:"DNS names for the TLS certificate"`
	Type       string   `yaml:"type" default:"literal" helptext:"How to setup TLS in this cluster (literal, self-signed, acm, etc.)"`
	Namespace  string   `yaml:"namespace" default:"omni-streaming" helptext:"Namespace where the TLS secrets are created"`
	CertPath   string   `yaml:"cert_path" path:"true" helptext:"Path to certificate file (for literal type)"`
	KeyPath    string   `yaml:"key_path" path:"true" helptext:"Path to key file (for literal type)"`
	ChainPath  string   `yaml:"chain_path" helptext:"The fullchain cert.pem file. Prefered over cert.pem, so we can include our CA's intermediate certs without expecting them to be pre-installed on a user's system" path:"true"`
	CADstPath  string   `yaml:"ca_dst_path" default:"./ca.pem" helptext:"Destination path for CA certificate (for self-signed type)"`
}

type EKSConfig struct {
	OmniverseStack                string               `yaml:"omniverse_stack" default:"ovonsm" helptext:"Terraform module stack name"`
	UseLBM                        bool                 `yaml:"use_lbm" default:"false" helptext:"Use Load Balancer Manager"`
	BaseDomain                    string               `yaml:"base_domain" helptext:"Base domain for the cluster"`
	AvailabilityZones             []string             `yaml:"availability_zones" helptext:"List of availability zones to use for the cluster"`
	NodeAMIId                     string               `yaml:"node_ami_id" helptext:"AMI ID for EKS nodes. If empty, uses latest EKS-optimized AMI for the region"`
	NodeGroups                    map[string]NodeGroup `yaml:"node_group" helptext:"Map of EKS node groups to create with instance type, capacities, and labels"`
	ComputeInstanceType           string               `yaml:"compute_instance_type" helptext:"Override instance type for the 'compute' node pool"`
	GPUInstanceType               string               `yaml:"gpu_instance_type" helptext:"Override instance type for the 'gpu' node pool"`
	EnableCloudWatchObservability *bool                `yaml:"enable_cloudwatch_observability" default:"true" helptext:"Enable the Amazon CloudWatch Observability addon and logging stack (defaults to true if not set)"`
	EnableEBSCsiDriver            *bool                `yaml:"enable_ebs_csi_driver" default:"true" helptext:"Enable the AWS EBS CSI driver addon and storage classes (defaults to true if not set)"`
	ClusterVersion                string               `yaml:"cluster_version" default:"1.32" helptext:"The version of k8s to install the stack into."`
	EnableLLSVMOperatorPolicy     *bool                `yaml:"enable_lls_vm_operator_policy" default:"false" helptext:"Attach IAM policy to node role for LLS VM operator permissions"`
	EnableLLSLoadBalancer         *bool                `yaml:"enable_lls_load_balancer" default:"false" helptext:"Deploy a Network Load Balancer for LLS UDP traffic"`
	EnableAvsimS3Bucket           *bool                `yaml:"enable_avsim_s3bucket" default:"false" helptext:"Create the AVSIM S3 bucket (defaults to false if not set)"`

	EnableRPVMNodes  *bool  `yaml:"enable_rpvm_nodes" default:"true" helptext:"Enable dedicated RPVM (Remote Physical Virtual Machine) node group with taints (defaults to true)"`
	RPVMNodeCount    int    `yaml:"rpvm_node_count" default:"3" helptext:"Number of RPVM nodes to create"`
	RPVMInstanceType string `yaml:"rpvm_instance_type" default:"m5.xlarge" helptext:"Instance type for RPVM nodes"`

	// VPC Flow Logs
	EnableFlowLogs *bool `yaml:"enable_flow_logs" default:"false" helptext:"Enable VPC Flow Logs in the cluster VPC"`

	// Storage Service IAM Roles
	StorageEnabled                      *bool    `yaml:"storage_enabled" default:"false" helptext:"Enable storage service IAM roles for IRSA-based S3 access"`
	StorageNamespace                    string   `yaml:"storage_namespace" default:"storage-api" helptext:"Kubernetes namespace for storage service"`
	StorageServiceAccountName           string   `yaml:"storage_service_account_name" default:"storage-service" helptext:"Service account name for storage service"`
	StorageAccessRoleMaxSessionDuration int      `yaml:"storage_access_role_max_session_duration" default:"7200" helptext:"Max session duration for storage access role in seconds"`
	StorageExternalID                   string   `yaml:"storage_external_id" helptext:"External ID for storage access role (optional)"`
	StorageS3BucketARNs                 []string `yaml:"storage_s3_bucket_arns" helptext:"S3 bucket ARNs the storage service should have access to"`

	// Notification Infrastructure
	Notifications NotificationsInfraConfig `yaml:"notifications" helptext:"Configuration for notification infrastructure (SQS, optional S3)"`

	// Autoscaling: enhanced auto-scaling for compute and GPU node groups. When set, enable_autoscaling is true and options are passed to Terraform.
	Autoscaling EKSAutoscalingConfig `yaml:"autoscaling" default:"{}" helptext:"EKS autoscaling options. When present, enables CloudWatch-based scale up/down; omit to use Terraform defaults (autoscaling off)."`
}

// EKSAutoscalingConfig configures EKS node group autoscaling.
type EKSAutoscalingConfig struct {
	Enabled            *bool `yaml:"enabled" default:"true" helptext:"Enable enhanced auto-scaling (default true when autoscaling block is present)"`
	CooldownSec        int   `yaml:"cooldown_period" default:"300" helptext:"Cooldown period for scale operations in seconds (default 300)"`
	ScaleUpThreshold   int   `yaml:"scale_up_threshold" default:"70" helptext:"CPU threshold percentage to scale up (0-100, default 70)"`
	ScaleDownThreshold int   `yaml:"scale_down_threshold" default:"30" helptext:"CPU threshold percentage to scale down (0-100, default 30)"`

	EnableSpotInstances *bool `yaml:"enable_spot_instances" default:"false" helptext:"Use spot instances for cost optimization (default false)"`
	SpotInstancePct     int   `yaml:"spot_instance_percentage" default:"0" helptext:"Percentage of spot instances (0-100, default 0)"`

	PollingIntervalSec int `yaml:"polling_interval" default:"30" helptext:"Polling interval for scaling metrics in seconds (default 30)"`

	GPUEnabled  *bool `yaml:"gpu_enabled" default:"true" helptext:"Enable GPU node auto-scaling (default true)"`
	GPUMinNodes int   `yaml:"gpu_min_nodes" default:"0" helptext:"Minimum GPU nodes for autoscaling (default 0)"`
	GPUMaxNodes int   `yaml:"gpu_max_nodes" default:"10" helptext:"Maximum GPU nodes for autoscaling (default 10)"`

	ComputeEnabled  *bool `yaml:"compute_enabled" default:"true" helptext:"Enable compute node auto-scaling (default true)"`
	ComputeMinNodes int   `yaml:"compute_min_nodes" default:"1" helptext:"Minimum compute nodes for autoscaling (default 1)"`
	ComputeMaxNodes int   `yaml:"compute_max_nodes" default:"20" helptext:"Maximum compute nodes for autoscaling (default 20)"`

	Metrics []string `yaml:"metrics" default:"CPUUtilization, MemoryUtilization" helptext:"CloudWatch metrics for scaling (default CPUUtilization, MemoryUtilization)"`

	EnablePredictiveScaling *bool `yaml:"enable_predictive_scaling" default:"false" helptext:"Enable predictive scaling from historical data (default false)"`
	PredictiveScalingDays   int   `yaml:"predictive_scaling_forecast_days" default:"7" helptext:"Days to forecast for predictive scaling (default 7)"`

	NotificationTopicARN string `yaml:"notification_topic_arn" default:"" helptext:"SNS topic ARN for autoscaling notifications (optional)"`
	EnableAlerts         *bool  `yaml:"enable_alerts" default:"true" helptext:"Enable CloudWatch alarms for scale events (default true)"`
}

type NodeGroup struct {
	InstanceType                string            `yaml:"instance_type" helptext:"EC2 instance type (EKS), or Azure VM SKU if vm_size is unset (AKS)"`
	VMSize                      string            `yaml:"vm_size" helptext:"Azure VM size for this pool (AKS); preferred over instance_type for AKS"`
	DesiredCapacity             int               `yaml:"desired_capacity" helptext:"Desired node count for this node group"`
	MaxCapacity                 int               `yaml:"max_capacity" helptext:"Maximum node count for this node group"`
	MinCapacity                 int               `yaml:"min_capacity" helptext:"Minimum node count for this node group"`
	CapacityReservationGroupARN string            `yaml:"capacity_reservation_group_arn" helptext:"Optional EC2 Capacity Reservation Resource Group ARN to target from this node group"`
	MIGEnabled                  *bool             `yaml:"mig_enabled" default:"false" helptext:"When true, label this pool for MIG (workload-type=mig, node-group=<pool name>); pair with deploy-gpu-operator.mig (omit for unset; only explicit true enables MIG labels)"`
	MIGGPUInstanceProfile       string            `yaml:"mig_gpu_instance_profile" helptext:"AKS only: Azure gpu_instance profile (e.g. MIG1g) when mig_enabled; overrides aks.mig.gpu_instance_profile for this pool"`
	Labels                      map[string]string `yaml:"labels" helptext:"Kubernetes labels to apply to nodes in this node group"`
	Taints                      []NodeGroupTaint  `yaml:"taints" helptext:"Kubernetes taints to apply to nodes in this node group"`
}

// MIGEnabledValue is true when mig_enabled is set to true. Nil or false yields false.
func (g NodeGroup) MIGEnabledValue() bool {
	return g.MIGEnabled != nil && *g.MIGEnabled
}

type NodeGroupTaint struct {
	Key    string `yaml:"key" helptext:"Taint key"`
	Value  string `yaml:"value" helptext:"Taint value"`
	Effect string `yaml:"effect" helptext:"Taint effect (NoSchedule, PreferNoSchedule, or NoExecute)"`
}

// NotificationsInfraConfig configures the notification infrastructure (S3 bucket and/or SQS queue)
// Two independent controls:
// - AutoCreateS3Bucket: Whether to auto-create a new S3 bucket for notifications
// - NotificationsEnabled: Whether to create SQS queue for notifications
//
// Combinations:
// | AutoCreateS3Bucket.Enabled | NotificationsEnabled | Result                          |
// |---------------------------|---------------------|----------------------------------|
// | false                     | false               | Nothing created                  |
// | false                     | true                | SQS subscribed to SNS (from s3_buckets sns_arn) |
// | true                      | false               | S3 bucket only                   |
// | true                      | true                | S3 bucket + SQS wired to S3      |
type NotificationsInfraConfig struct {
	AutoCreateS3Bucket   AutoCreateS3BucketConfig `yaml:"auto_create_s3_bucket" helptext:"Configuration for auto-creating an S3 bucket for notifications"`
	NotificationsEnabled bool                     `yaml:"notifications_enabled" default:"false" helptext:"Create SQS queue for notifications"`
}

// AutoCreateS3BucketConfig configures automatic S3 bucket creation for notifications
type AutoCreateS3BucketConfig struct {
	Enabled    *bool  `yaml:"enabled" default:"false" helptext:"Enable automatic S3 bucket creation for notifications"`
	NamePrefix string `yaml:"name_prefix" default:"dante-" helptext:"Prefix for bucket name. Bucket name = {name_prefix}{cluster_name}-s3"`
}

type MIGConfig struct {
	Enabled            bool   `yaml:"enabled" default:"false"`
	VMType             string `yaml:"vm_type" default:"Standard_NC40ads_H100_v5"`
	GPUInstanceProfile string `yaml:"gpu_instance_profile" default:"MIG1g"`
	Strategy           string `yaml:"strategy" default:"single"`
	NodeCount          int    `yaml:"node_count" default:"2"`
	MinCount           int    `yaml:"min_count" default:"1"`
	MaxCount           int    `yaml:"max_count" default:"5"`
	EnableAutoscaling  *bool  `yaml:"enable_autoscaling" default:"true"`
	DriverVersion      string `yaml:"driver_version" default:"580.126.09" helptext:"NVIDIA driver version for MIG support (requires 580+ for H100)"`
}

type AKSConfig struct {
	ResourceGroup     string               `yaml:"resource_group_name" helptext:"The Azure Resource Group to deploy the AKS cluster in"`
	BaseDomain        string               `yaml:"base_domain"`
	SubscriptionID    string               `yaml:"subscription_id" helptext:"The Azure Subscription ID to deploy the AKS cluster in"`
	TenantID          string               `yaml:"tenant_id" helptext:"The Azure Tenant ID to deploy the AKS cluster in"`
	ClientID          string               `yaml:"client_id" helptext:"The Azure Client ID to deploy the AKS cluster in"`
	ClientSecret      string               `yaml:"client_secret" helptext:"The Azure Client Secret to deploy the AKS cluster in"`
	ClusterName       string               `yaml:"cluster_name" helptext:"The name of the AKS cluster to deploy"`
	KubernetesVersion string               `yaml:"kubernetes_version" helptext:"If set, override the AKS Kubernetes version"`
	NodeGroups        map[string]NodeGroup `yaml:"node_group" helptext:"Named AKS node pools (vm_size, capacities, labels, taints); omit for Terraform defaults (gpupool, cachepool, optional migpool from aks.mig)"`
	MIG               MIGConfig            `yaml:"mig" helptext:"Multi-Instance GPU configuration (defaults for migpool when node_group is empty, or inject migpool when aks.mig.enabled has no mig_enabled pool)"`
}

type Microk8sConfig struct {
	KubernetesVersion string `yaml:"kubernetes_version" default:"1.32" helptext:"The version of MicroK8s to install"`
}
type Config struct {
	ClusterName          string         `yaml:"cluster_name" default:"" helptext:"Name of the cluster"`
	GPUNodes             int            `yaml:"gpu_nodes" default:"1" helptext:"Number of GPU nodes"`
	ComputeNodes         int            `yaml:"compute_nodes" default:"2" helptext:"Number of non-GPU nodes"`
	OutputKubeConfigPath string         `yaml:"output_kubeconfig" default:"kubeconfig.yaml" path:"true" helptext:"Path to save the kubeconfig file"`
	ResourceOwnerEmail   string         `yaml:"resource_owner_email" helptext:"Email address of the resource owner"`
	SkipApply            bool           `yaml:"skip_apply" helptext:"If true, skips just the apply step. Run at your own risk."`
	Skip                 bool           `yaml:"skip" default:"false" helptext:"If true, skip this task"`
	EKS                  EKSConfig      `yaml:"eks" helptext:"EKS-specific configuration"`
	AKS                  AKSConfig      `yaml:"aks" helptext:"AKS-specific configuration"`
	TLS                  TLSConfig      `yaml:"tls" helptext:"TLS configuration"`
	Microk8s             Microk8sConfig `yaml:"microk8s" helptext:"MicroK8s configuration"`
}
