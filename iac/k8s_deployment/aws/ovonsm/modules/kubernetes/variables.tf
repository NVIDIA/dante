# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

variable "service_ipv4_cidr" {
  description = "CIDR block for Kubernetes service IP addresses"
  type        = string
}

variable "environment" {
  description = "Environment name (e.g., dev, staging, prod)"
  type        = string
}

variable "project_name" {
  description = "Name of the project"
  type        = string
  default     = "nvcf"
}

variable "tags" {
  description = "Default tags to apply to all resources"
  type        = map(string)
  default = {
    ManagedBy = "terraform"
  }
}

# Kubernetes Cluster Configuration
variable "kubernetes_version" {
  description = "Kubernetes version to use"
  type        = string
}

variable "kubernetes_cluster_id" {
  description = "The name/id of the Kubernetes cluster"
  type        = string
  default     = null
}

variable "kubernetes_api_endpoint" {
  description = "Endpoint for the Kubernetes API server"
  type        = string
  default     = null
}

variable "kubernetes_ca_certificate" {
  description = "Base64 encoded certificate data required to communicate with the cluster"
  type        = string
  default     = null
}

variable "node_pools" {
  description = "Map of node pool definitions"
  type = map(object({
    desired_size    = number
    min_size       = number
    max_size       = number
    instance_types = list(string)
    disk_size      = number
    labels         = map(string)
    taints         = list(object({
      key    = string
      value  = string
      effect = string
    }))
  }))
}

# Storage Configuration
variable "storage_classes" {
  description = "Map of storage class definitions"
  type = map(object({
    provisioner = string
    parameters  = map(string)
    volume_binding_mode = string
    allow_volume_expansion = bool
  }))
  default = {}
}

# Network Configuration
variable "network_config" {
  description = "Network configuration for the cluster"
  type = object({
    vpc_cidr             = string
    availability_zones   = list(string)
    private_subnet_cidrs = list(string)
    public_subnet_cidrs  = list(string)
  })
}

variable "tgw_subnets" {
  description = "List of subnet IDs connected to transit gateway"
  type        = list(string)
  default     = []
}

# Security Configuration
variable "cluster_security_config" {
  description = "Security configuration for the cluster"
  type = object({
    enable_private_endpoint = bool
    enable_public_endpoint  = bool
    allowed_cidr_blocks    = list(string)
  })
  default = {
    enable_private_endpoint = true
    enable_public_endpoint  = true
    allowed_cidr_blocks    = ["0.0.0.0/0"]
  }
}

variable "cluster_endpoint" {
  description = "Endpoint for the EKS cluster"
  type        = string
  default     = ""
}

variable "cluster_certificate_authority_data" {
  description = "Base64 encoded certificate data required to communicate with the cluster"
  type        = string
  default     = ""
}

variable "cluster_name" {
  description = "Name of the EKS cluster"
  type        = string
  default     = ""
}

variable "region" {
  description = "AWS region"
  type        = string
}

variable "vpc_id" {
  description = "VPC ID where the EKS cluster is deployed. If null, a new VPC will be created"
  type        = string
  default     = null
}

variable "domain_name" {
  description = "Domain name for External DNS"
  type        = string
  default     = ""
}

variable "grafana_admin_password" {
  description = "Admin password for Grafana"
  type        = string
  default     = "admin"
  sensitive   = true
} 
