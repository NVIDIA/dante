# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# =============================================================================
# Storage Module Variables
# =============================================================================
# Variables for the storage-service IAM roles for IRSA-based S3 access.

variable "cluster_name" {
  description = "Name of the EKS cluster"
  type        = string
}

variable "oidc_provider_arn" {
  description = "ARN of the OIDC provider for the EKS cluster"
  type        = string
}

variable "oidc_provider_url" {
  description = "URL of the OIDC provider for the EKS cluster"
  type        = string
}

variable "namespace" {
  description = "Kubernetes namespace where the storage service will be deployed"
  type        = string
  default     = "storage-api"
}

variable "service_account_name" {
  description = "Name of the Kubernetes service account for the storage service"
  type        = string
  default     = "storage-service"
}

variable "access_role_max_session_duration" {
  description = "Maximum session duration for the access role in seconds (1 hour = 3600, max = 43200)"
  type        = number
  default     = 7200 # 2 hours
  validation {
    condition     = var.access_role_max_session_duration >= 3600 && var.access_role_max_session_duration <= 43200
    error_message = "Max session duration must be between 3600 (1 hour) and 43200 (12 hours)."
  }
}

variable "s3_bucket_arns" {
  description = "List of S3 bucket ARNs the access role should have access to"
  type        = list(string)
  default     = []
}

variable "external_id" {
  description = "External ID for assuming the access role (optional, for additional security)"
  type        = string
  default     = ""
}

variable "tags" {
  description = "A map of tags to add to all resources"
  type        = map(string)
  default     = {}
}
