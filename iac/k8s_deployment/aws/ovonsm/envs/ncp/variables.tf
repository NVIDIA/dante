# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

variable "region" {
  description = "AWS region"
  type        = string
}

variable "cluster_name" {
  description = "Name of the EKS cluster"
  type        = string
}

variable "cluster_version" {
  description = "Kubernetes version to use for the EKS cluster"
  type        = string
}



variable "vpc_id" {
  description = "ID of the VPC where the EKS cluster will be created"
  type        = string
}

variable "subnets" {
  description = "List of subnet IDs for the EKS cluster"
  type        = list(string)
}

variable "tgw_subnets" {
  description = "List of subnet IDs for the transit gateway"
  type        = list(string)
  default     = []
}

variable "node_pools" {
  description = "Map of node pools to create"
  type = map(object({
    instance_type    = string
    desired_capacity = number
    max_capacity     = number
    min_capacity     = number
    labels           = map(string)
  }))
}

variable "node_ami_id" {
  description = "AMI ID for the EKS worker nodes"
  type        = string
  default     = null
}

variable "service_ipv4_cidr" {
  description = "CIDR block for Kubernetes service IP addresses"
  type        = string
  default     = "10.100.0.0/16"
}

variable "ssh_public_key" {
  description = "SSH public key for accessing the worker nodes"
  type        = string
}

variable "tags" {
  description = "A map of tags to add to all resources"
  type        = map(string)
  default     = {}
}

variable "environment" {
  description = "Environment name for the cluster"
  type        = string
  default     = "ncp"
}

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

variable "vpc_cidr" {
  description = "CIDR block for the VPC"
  type        = string
  default     = "10.0.0.0/16"
}

variable "availability_zones" {
  description = "List of availability zones to use"
  type        = list(string)
  default     = ["us-west-2a", "us-west-2b", "us-west-2c"]
}

variable "private_subnet_cidrs" {
  description = "List of CIDR blocks for private subnets"
  type        = list(string)
  default     = ["10.0.1.0/24", "10.0.2.0/24", "10.0.3.0/24"]
}

variable "public_subnet_cidrs" {
  description = "List of CIDR blocks for public subnets"
  type        = list(string)
  default     = ["10.0.101.0/24", "10.0.102.0/24", "10.0.103.0/24"]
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
