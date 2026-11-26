# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Cluster Settings
variable "project_name" {
  description = "Name of the project"
  type        = string
  default     = "nvcf-byoc"
}

variable "environment" {
  description = "Environment name (e.g., dev, staging, prod)"
  type        = string
  default     = "byoc"
}

variable "cluster_name" {
  description = "Name of the EKS cluster"
  type        = string
}

variable "cluster_version" {
  description = "Kubernetes version to use for the EKS cluster"
  type        = string
  default     = "1.31"
}

variable "region" {
  description = "AWS region to deploy the cluster"
  type        = string
  default     = null
}

variable "gpu_instance_count_override" {
  type        = number
  description = "The number of GPUs deploy in the GPU node group. If not null, overrides node_pools['gpu'].desired_capacity, as well as max and min."
  default     = null
}

variable "gpu_instance_type_override" {
  type        = string
  description = "The instance type of the GPU nodes in the GPU node group. If not null, overrides node_pools['gpu'].instance_type"
  default     = null
}

variable "compute_instance_count_override" {
  type        = number
  description = "The number of node to deploy in the compute node group. If not null, overrides node_pools['compute'].desired_capacity, as well as max and min."
  default     = null
}

variable "compute_instance_type_override" {
  type        = string
  description = "The instance type of the nodes in the compute node group. If not null, overrides node_pools['compute'].instance_type"
  default     = null
}


# Node Pool Settings
variable "node_pools" {
  description = "Map of node pool configurations."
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
  default = {
    "compute" = {
      instance_type    = "m5.8xlarge"
      desired_capacity = 2
      max_capacity     = 2
      min_capacity     = 2
      labels = {
        "node-type" = "compute"
      }
      taints = []
    },
    "gpu" = {
      instance_type    = "g6e.4xlarge"
      desired_capacity = 4
      max_capacity     = 4
      min_capacity     = 4
      labels = {
        "node-type"      = "gpu"
        "nvidia.com/gpu" = "true"
      }
      taints = []
    }
  }
}

# AMI
variable "node_ami_id" {
  description = "ID of the AMI to use for the EKS nodes."
  type        = string
  default     = null
}

# Networking Settings
variable "service_ipv4_cidr" {
  description = "CIDR block for Kubernetes service IP addresses"
  type        = string
  default     = "172.20.0.0/16"
}

variable "dns_cluster_ip" {
  description = "DNS cluster IP for the EKS cluster. If null, will calculate from service_ipv4_cidr"
  type        = string
  default     = null
}

variable "vpc_id" {
  description = "ID of the VPC where the cluster will be deployed. If null, a new VPC will be created"
  type        = string
  default     = null
}

variable "vpc_cidr" {
  description = "CIDR block for the VPC (only used if creating new VPC)"
  type        = string
  default     = "10.22.0.0/16"
}

variable "availability_zones" {
  description = "List of availability zones to use (only used if creating new VPC)"
  type        = list(string)
  default     = null
}

variable "node_availability_zones" {
  description = "If passed, pins all worker nodes to a subset of AZs. This is useful for performance use cases, but sacrifices availability. If null, uses all availability_zones"
  type        = list(string)
  default     = null
}

variable "private_subnet_cidrs" {
  description = "List of CIDR blocks for private subnets (only used if creating new VPC)."
  type        = list(string)
  default = [
    "10.22.0.0/20",
    "10.22.16.0/20",
    "10.22.32.0/20"
  ]
}

variable "public_subnet_cidrs" {
  description = "List of CIDR blocks for public subnets (only used if creating new VPC)."
  type        = list(string)
  default = [
    "10.22.101.0/24",
    "10.22.102.0/24",
    "10.22.103.0/24"
  ]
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

# SSH Key
variable "ssh_public_key" {
  description = "SSH public key for node access"
  type        = string
  default     = null
}

variable "create_nat_gateways" {
  description = "Whether to create NAT gateways"
  type        = bool
  default     = true
}

variable "tags" {
  description = "A map of tags to add to all resources"
  type        = map(string)
  default = {
    Environment = "byoc"
    Project     = "nvcf"
    ManagedBy   = "terraform"
  }
}

variable "node_root_volume_size" {
  description = "Size of the root volume for regular nodes in GB"
  type        = number
  default     = 20 # Default to 20GB if not specified
}

variable "gpu_node_root_volume_size" {
  description = "Size of the root volume for GPU nodes in GB"
  type        = number
  default     = 100 # Default to 100GB for GPU nodes if not specified
}

variable "enable_flow_logs" {
  description = "Enable VPC Flow Logs in the underlying VPC"
  type        = bool
  default     = false
}

variable "enable_cloudwatch_observability" {
  description = "Whether to enable the Amazon CloudWatch Observability addon stack"
  type        = bool
  default     = true
}

variable "cloudwatch_addon_version" {
  description = "Version string for amazon-cloudwatch-observability EKS add-on (e.g., vX.Y.Z-eksbuild.N). Null to use default."
  type        = string
  default     = null
}

variable "enable_ebs_csi_driver" {
  description = "Whether to enable the AWS EBS CSI driver and related storage classes"
  type        = bool
  default     = false
}

# LLS (Low Latency Streaming) VM operator IAM policy flag
variable "enable_lls_vm_operator_policy" {
  description = "Attach additional IAM policy to node role for LLS VM operator EC2/ELB permissions"
  type        = bool
  default     = false
}

# LLS compatibility toggle: allow PassRole on EKS node role
variable "lls_allow_passrole_on_node_role" {
  description = "Compatibility toggle: also allow iam:PassRole on the EKS node role for LLS VM operator. Default is false (use dedicated role only)."
  type        = bool
  default     = false
}

# S3 Bucket Configuration
variable "create_s3_buckets" {
  description = "Flag for S3 bucket creation"
  type        = bool
  default     = true
}

variable "s3_bucket_name" {
  description = "Name of the S3 bucket for data storage"
  type        = string
  default     = "byoc-avsim"
}

variable "s3_buckets" {
  description = "Map of S3 bucket configurations"
  type = map(object({
    bucket_name        = string
    versioning_enabled = optional(bool, true)
    encryption_enabled = optional(bool, true)
    public_access_block = optional(object({
      block_public_acls       = bool
      block_public_policy     = bool
      ignore_public_acls      = bool
      restrict_public_buckets = bool
      }), {
      block_public_acls       = true
      block_public_policy     = true
      ignore_public_acls      = true
      restrict_public_buckets = true
    })
    tags = optional(map(string), {})
  }))
  default = null
}

# Auto-Scaling Configuration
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

# LLS Network Load Balancer Configuration
variable "deploy_lls_nlb" {
  description = "Whether to deploy the LLS Network Load Balancer for UDP traffic"
  type        = bool
  default     = false
}

variable "lls_nlb_listener_port" {
  description = "Port for the LLS NLB UDP listener"
  type        = number
  default     = 5004
}

# RPVM Node Group Configuration
variable "enable_rpvm_nodes" {
  description = "Whether to enable RPVM node group with dedicated EIPs"
  type        = bool
  default     = true
}

variable "rpvm_node_group_instance_type" {
  description = "Instance type for RPVM nodes"
  type        = string
  default     = "m5.2xlarge"
}

variable "rpvm_node_group_desired_capacity" {
  description = "Desired number of RPVM nodes"
  type        = number
  default     = 3
}

variable "rpvm_node_group_min_capacity" {
  description = "Minimum number of RPVM nodes"
  type        = number
  default     = 3
}

variable "rpvm_node_group_max_capacity" {
  description = "Maximum number of RPVM nodes"
  type        = number
  default     = 3
}

variable "rpvm_node_root_volume_size" {
  description = "Size of the root volume for RPVM nodes in GB"
  type        = number
  default     = 100
}

# =============================================================================
# Storage Service Configuration
# =============================================================================

variable "storage" {
  description = "Storage service configuration for IRSA-based S3 access"
  type = object({
    enabled                          = optional(bool, false)
    namespace                        = optional(string, "storage-api")
    service_account_name             = optional(string, "storage-service")
    access_role_max_session_duration = optional(number, 7200)
    external_id                      = optional(string, "")
    s3_bucket_arns                   = optional(list(string), [])
  })
  default = {
    enabled                          = false
    namespace                        = "storage-api"
    service_account_name             = "storage-service"
    access_role_max_session_duration = 7200
    external_id                      = ""
    s3_bucket_arns                   = []
  }
}

# =============================================================================
# Notifications Infrastructure Configuration
# =============================================================================
# Two independent controls:
# - create_s3_bucket: Whether to create a new S3 bucket (independent of notifications)
# - notifications_enabled: Whether to create SQS queue for notifications
#
# Combinations:
# | create_s3_bucket | notifications_enabled | Result                          |
# |------------------|----------------------|----------------------------------|
# | false            | false                | Nothing created                  |
# | false            | true                 | SQS subscribed to existing SNS   |
# | true             | false                | S3 bucket only                   |
# | true             | true                 | S3 bucket + SQS wired to S3      |

variable "notifications" {
  description = "Notification infrastructure configuration"
  type = object({
    create_s3_bucket       = optional(bool, false)
    notifications_enabled  = optional(bool, false)
    existing_sns_topic_arn = optional(string, "")
    bucket_name_prefix     = optional(string, "dante-")
  })
  default = {
    create_s3_bucket       = false
    notifications_enabled  = false
    existing_sns_topic_arn = ""
    bucket_name_prefix     = "dante-"
  }
}
