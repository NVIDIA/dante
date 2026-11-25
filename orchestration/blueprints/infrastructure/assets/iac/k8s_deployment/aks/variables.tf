# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

variable "subscription_id" {
  description = "Subscription ID"
  type = string
}

variable "tenant_id" {
  description = "Azure Tenant ID"
  type        = string
}

variable "client_id" {
  description = "Azure Client ID (Service Principal ID)"
  type        = string
}

variable "client_secret" {
  description = "Azure Client Secret (Service Principal Secret)"
  type        = string
  sensitive   = true
}


variable "resource_group_name" {
  description = "Name of the resource group"
  type        = string
}

variable "location" {
  description = "Azure region to deploy the resources"
  type        = string
  default     = "eastus"
}

variable "cluster_name" {
  description = "Name of the AKS cluster"
  type        = string
}

variable "dns_prefix" {
  description = "DNS prefix for the AKS cluster"
  type        = string
  default     = "dante"
}

variable "kubernetes_version" {
  description = "Kubernetes version"
  type        = string
  default     = "1.32.7"
}

variable "tags" {
  description = "Tags to apply to all resources"
  type        = map(string)
  default     = {}
}

# Additional node pools (Dante deploy-k8s passes this map; defaults match prior gpupool/cachepool)
variable "node_pools" {
  description = "Named user node pools (keys = pool names, max 12 chars lowercase alphanumeric)"
  type = map(object({
    vm_size                  = string
    node_count               = number
    min_count                = number
    max_count                = number
    auto_scaling_enabled     = bool
    node_labels              = map(string)
    node_taints = list(object({
      key    = string
      value  = string
      effect = string
    }))
    mig_enabled              = bool
    mig_gpu_instance_profile = string
  }))
  default = {
    gpupool = {
      vm_size              = "Standard_NV36ads_A10_v5"
      node_count           = 2
      min_count            = 1
      max_count            = 2
      auto_scaling_enabled = true
      node_labels = {
        "node-type"      = "gpu"
        "nvidia.com/gpu" = "true"
      }
      node_taints              = []
      mig_enabled              = false
      mig_gpu_instance_profile = ""
    }
    cachepool = {
      vm_size              = "Standard_D8s_v3"
      node_count           = 1
      min_count            = 1
      max_count            = 1
      auto_scaling_enabled = false
      node_labels          = {}
      node_taints              = []
      mig_enabled              = false
      mig_gpu_instance_profile = ""
    }
  }
}

# Agent Pool Variables
variable "agentpool_vm_size" {
  description = "VM size for agent pool"
  type        = string
  default     = "Standard_D2_v2"
}

variable "agentpool_node_count" {
  description = "Number of nodes in agent pool"
  type        = number
  default     = 1
}

# Log Analytics Variables
variable "log_analytics_retention_days" {
  description = "Number of days to retain logs in the Log Analytics workspace"
  type        = number
  default     = 30
}
