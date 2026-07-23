# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

variable "region" {
  description = "AWS region"
  type        = string
}

variable "cluster_name" {
  description = "EKS cluster name"
  type        = string
}

variable "tags" {
  description = "Tags to apply to created resources"
  type        = map(string)
  default     = {}
}

variable "enable_cloudwatch_observability" {
  description = "Whether to enable the Amazon CloudWatch Observability addon"
  type        = bool
  default     = true
}

variable "cloudwatch_addon_version" {
  description = "Version string for amazon-cloudwatch-observability EKS add-on (e.g., vX.Y.Z-eksbuild.N). Null to use default."
  type        = string
  default     = null
}

variable "cloudwatch_metrics_collection_interval" {
  description = "Interval in seconds for collecting CloudWatch metrics"
  type        = number
  default     = 20
}

variable "cloudwatch_log_retention_days" {
  description = "Number of days to retain CloudWatch logs"
  type        = number
  default     = 7
}

variable "enable_container_insights" {
  description = "Enable Container Insights metrics"
  type        = bool
  default     = true
}

variable "enable_app_signals" {
  description = "Enable Application Signals configuration"
  type        = bool
  default     = true
}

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

variable "oidc_provider_arn" {
  description = "ARN of the EKS OIDC provider"
  type        = string
}

variable "oidc_provider_url" {
  description = "URL of the EKS OIDC provider"
  type        = string
}

