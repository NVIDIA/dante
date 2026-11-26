# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# AWS Provider Configuration
variable "region" {
  description = "AWS region"
  type        = string
}

variable "aws_profile" {
  description = "AWS profile to use for authentication"
  type        = string
  default     = "default"
}

# Base Module Variables (inherited from base module but required here for type checking)
variable "project_name" {
  description = "Name of the project (inherited from base module)"
  type        = string
}

variable "environment" {
  description = "Environment name (e.g., dev, staging, prod) (inherited from base module)"
  type        = string
}

variable "kubernetes_version" {
  description = "Kubernetes version to use (inherited from base module)"
  type        = string
}

variable "service_ipv4_cidr" {
  description = "CIDR block for Kubernetes service IP addresses"
  type        = string
}

variable "dns_cluster_ip" {
  description = "DNS cluster IP for the EKS cluster. If null, will calculate from service_ipv4_cidr"
  type        = string
  default     = null
}

variable "node_pools" {
  description = "Map of node pools to create"
  type = map(object({
    instance_type                  = string
    desired_capacity               = number
    max_capacity                   = number
    min_capacity                   = number
    capacity_reservation_group_arn = optional(string)
    labels                         = map(string)
    taints = optional(list(object({
      key    = string
      value  = string
      effect = string
    })), [])
  }))
  default = {}
}

variable "cluster_security_config" {
  description = "Security configuration for the cluster (inherited from base module)"
  type = object({
    enable_private_endpoint = bool
    enable_public_endpoint  = bool
    allowed_cidr_blocks     = list(string)
  })
}

variable "tags" {
  description = "A map of tags to add to all resources"
  type        = map(string)
  default     = {}
}

# VPC Configuration
variable "vpc_id" {
  description = "ID of existing VPC to use. If null, a new VPC will be created"
  type        = string
  default     = null
}

variable "vpc_cidr" {
  description = "CIDR block for the VPC (only used if creating new VPC)"
  type        = string
  default     = null
}

variable "availability_zones" {
  description = "List of availability zones to use (only used if creating new VPC)"
  type        = list(string)
  default     = null
}

variable "node_availability_zones" {
  description = "If passed, pins all worker nodes to this subset of AZs. This is useful for performance use cases, but sacrifices availability. If null, uses all availability_zones"
  type        = list(string)
  default     = null
}

variable "private_subnet_cidrs" {
  description = "List of CIDR blocks for private subnets (only used if creating new VPC)"
  type        = list(string)
  default     = null
}

variable "public_subnet_cidrs" {
  description = "List of CIDR blocks for public subnets (only used if creating new VPC)"
  type        = list(string)
  default     = null
}

variable "subnets" {
  description = "List of subnet IDs for the EKS cluster (only used if using existing VPC)"
  type        = list(string)
  default     = []
}

variable "tgw_subnets" {
  description = "List of subnet IDs for the transit gateway"
  type        = list(string)
  default     = []
}

variable "ssh_public_key" {
  description = "SSH public key for node access"
  type        = string
  default     = null
}

variable "node_ami_id" {
  description = "Custom AMI ID for nodes. If not provided, the latest Ubuntu 22.04 EKS-optimized AMI will be used."
  type        = string
  default     = null
}

variable "gpu_node_ami_id" {
  description = "Custom AMI ID for GPU nodes. If not provided, the AWS EKS recommended GPU AMI will be used when enabled."
  type        = string
  default     = null
}

variable "ubuntu_flavor" {
  description = "Ubuntu flavor codename for EKS-optimized images (e.g., jammy, noble)."
  type        = string
  default     = "jammy"
}

variable "ubuntu_version" {
  description = "Ubuntu version for EKS-optimized images (e.g., 22.04 for jammy, 24.04 for noble)."
  type        = string
  default     = "22.04"
}

#[removed] use_ssm_recommended_ami (SSM not permitted by deploy role)

variable "enable_gpu_nodes" {
  description = "Whether to enable GPU nodes"
  type        = bool
  default     = false
}

variable "gpu_node_group_instance_type" {
  description = "Instance type for GPU nodes"
  type        = string
  default     = "g4dn.xlarge"
}

variable "gpu_node_group_desired_capacity" {
  description = "Desired number of GPU nodes"
  type        = number
  default     = 1
}

variable "gpu_node_group_max_capacity" {
  description = "Maximum number of GPU nodes"
  type        = number
  default     = 3
}

variable "gpu_node_group_min_capacity" {
  description = "Minimum number of GPU nodes"
  type        = number
  default     = 0
}

variable "node_root_volume_size" {
  description = "Size of the root volume for regular nodes in GB"
  type        = number
  default     = 500 # Default to 500GB if not specified
}

variable "gpu_node_root_volume_size" {
  description = "Size of the root volume for GPU nodes in GB"
  type        = number
  default     = 500 # Default to 500GB for GPU nodes if not specified
}

variable "enable_rpvm_nodes" {
  description = "Whether to enable RPVM (Remote Physical Virtual Machine) nodes"
  type        = bool
  default     = true
}

variable "rpvm_node_group_instance_type" {
  description = "Instance type for RPVM nodes"
  type        = string
  default     = "m5.xlarge"
}

variable "rpvm_node_group_desired_capacity" {
  description = "Desired number of RPVM nodes"
  type        = number
  default     = 3
}

variable "rpvm_node_group_max_capacity" {
  description = "Maximum number of RPVM nodes"
  type        = number
  default     = 3
}

variable "rpvm_node_group_min_capacity" {
  description = "Minimum number of RPVM nodes"
  type        = number
  default     = 3
}

variable "rpvm_node_root_volume_size" {
  description = "Size of the root volume for RPVM nodes in GB"
  type        = number
  default     = 500
}

variable "ssh_key_name" {
  description = "Name of the SSH key pair to use for the nodes"
  type        = string
  default     = ""
}

variable "cluster_name" {
  description = "Name of the EKS cluster"
  type        = string
}

variable "create_nat_gateways" {
  description = "Whether to create NAT gateways"
  type        = bool
  default     = true
}

variable "enable_cloudwatch_observability" {
  description = "Whether to enable the Amazon CloudWatch Observability addon"
  type        = bool
  default     = true
}

variable "cloudwatch_log_retention_days" {
  description = "Number of days to retain CloudWatch logs"
  type        = number
  default     = 7
}

variable "cloudwatch_metrics_collection_interval" {
  description = "Interval in seconds for collecting CloudWatch metrics"
  type        = number
  default     = 20
}

variable "enable_container_insights" {
  description = "Whether to enable Container Insights for comprehensive monitoring"
  type        = bool
  default     = true
}

variable "enable_app_signals" {
  description = "Whether to enable Application Signals for application observability"
  type        = bool
  default     = true
}

# Toggle for AWS provider v5+ conflict resolution arguments on EKS addon
#
# Note: The CloudWatch addon in this module targets AWS provider v4 (resolve_conflicts).
# For AWS provider v5+ usage, use the dedicated v5 submodule.
#

variable "manage_cloudwatch_addon_in_module" {
  description = "If true, this module will manage the CloudWatch addon. Set to false when using the v5 submodule."
  type        = bool
  default     = true
}

# Regions where Application Signals is supported. Used to gate features automatically.
variable "app_signals_supported_regions" {
  description = "Map of regions where CloudWatch Application Signals is supported. Unknown regions default to false."
  type        = map(bool)
  default = {
    "us-east-1"      = true
    "us-east-2"      = true
    "us-west-2"      = true
    "eu-west-1"      = true
    "eu-central-1"   = true
    "ap-southeast-1" = true
    "ap-northeast-1" = true
  }
}

# Optional pin for CloudWatch Observability EKS add-on version.
# If null, AWS installs the default recommended version for the cluster.
variable "cloudwatch_addon_version" {
  description = "Version string for amazon-cloudwatch-observability EKS add-on (e.g., vX.Y.Z-eksbuild.N). Null to use default."
  type        = string
  default     = null
}

# LLS VM operator permissions
variable "enable_lls_vm_operator_policy" {
  description = "Attach additional IAM policy to node role for LLS VM operator EC2/ELB permissions"
  type        = bool
  default     = false
}

variable "lls_allow_passrole_on_node_role" {
  description = "Compatibility toggle: also allow iam:PassRole on the EKS node role for LLS VM operator. Default is false (use dedicated role only)."
  type        = bool
  default     = false
}

# Note: The following variables are inherited from the base module:
# - project_name
# - environment
# - tags
# - kubernetes_version
# - node_pools
# - cluster_security_config

# ========================================
# Auto-Scaling Configuration Variables
# ========================================

variable "enable_autoscaling" {
  description = "Whether to enable enhanced auto-scaling features"
  type        = bool
  default     = false
}

variable "autoscaling_cooldown_period" {
  description = "Cooldown period for auto-scaling operations in seconds"
  type        = number
  default     = 300
}

variable "autoscaling_polling_interval" {
  description = "Polling interval for auto-scaling metrics in seconds"
  type        = number
  default     = 30
}

variable "gpu_autoscaling_enabled" {
  description = "Whether to enable GPU-specific auto-scaling"
  type        = bool
  default     = true
}

variable "gpu_autoscaling_min_nodes" {
  description = "Minimum number of GPU nodes for auto-scaling"
  type        = number
  default     = 0
}

variable "gpu_autoscaling_max_nodes" {
  description = "Maximum number of GPU nodes for auto-scaling"
  type        = number
  default     = 10
}

variable "compute_autoscaling_enabled" {
  description = "Whether to enable compute-specific auto-scaling"
  type        = bool
  default     = true
}

variable "compute_autoscaling_min_nodes" {
  description = "Minimum number of compute nodes for auto-scaling"
  type        = number
  default     = 1
}

variable "compute_autoscaling_max_nodes" {
  description = "Maximum number of compute nodes for auto-scaling"
  type        = number
  default     = 20
}

variable "enable_spot_instances" {
  description = "Whether to enable spot instances for cost optimization"
  type        = bool
  default     = false
}

variable "spot_instance_percentage" {
  description = "Percentage of spot instances to use (0-100)"
  type        = number
  default     = 0
  validation {
    condition     = var.spot_instance_percentage >= 0 && var.spot_instance_percentage <= 100
    error_message = "Spot instance percentage must be between 0 and 100."
  }
}

variable "autoscaling_metrics" {
  description = "List of CloudWatch metrics to use for auto-scaling"
  type        = list(string)
  default     = ["CPUUtilization", "MemoryUtilization"]
}

variable "enable_predictive_scaling" {
  description = "Whether to enable predictive scaling based on historical data"
  type        = bool
  default     = false
}

variable "predictive_scaling_forecast_days" {
  description = "Number of days to forecast for predictive scaling"
  type        = number
  default     = 7
}

variable "autoscaling_notification_topic" {
  description = "SNS topic ARN for auto-scaling notifications"
  type        = string
  default     = null
}

variable "enable_autoscaling_alerts" {
  description = "Whether to enable CloudWatch alarms for auto-scaling events"
  type        = bool
  default     = true
}

variable "autoscaling_scale_up_threshold" {
  description = "Threshold percentage for scale up operations"
  type        = number
  default     = 70
  validation {
    condition     = var.autoscaling_scale_up_threshold > 0 && var.autoscaling_scale_up_threshold < 100
    error_message = "Scale up threshold must be between 0 and 100."
  }
}

variable "autoscaling_scale_down_threshold" {
  description = "Threshold percentage for scale down operations"
  type        = number
  default     = 30
  validation {
    condition     = var.autoscaling_scale_down_threshold > 0 && var.autoscaling_scale_down_threshold < 100
    error_message = "Scale down threshold must be between 0 and 100."
  }
}

variable "enable_ebs_csi_driver" {
  description = "Whether to enable the AWS EBS CSI driver and related storage classes"
  type        = bool
  default     = true
}

variable "enable_flow_logs" {
  description = "Enable VPC Flow Logs in the underlying VPC module"
  type        = bool
  default     = false
}
