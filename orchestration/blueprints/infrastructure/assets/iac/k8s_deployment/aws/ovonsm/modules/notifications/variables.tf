# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# =============================================================================
# Notifications Module Variables
# =============================================================================
# Variables for creating S3 bucket and/or SQS queue for storage notifications.
#
# Two independent controls:
# - create_s3_bucket: Whether to create a new S3 bucket
# - notifications_enabled: Whether to create SQS queue for notifications
#
# Combinations:
# | create_s3_bucket | notifications_enabled | Result                          |
# |------------------|----------------------|----------------------------------|
# | false            | false                | Nothing created                  |
# | false            | true                 | SQS subscribed to existing SNS   |
# | true             | false                | S3 bucket only                   |
# | true             | true                 | S3 bucket + SQS wired to S3      |

variable "cluster_name" {
  description = "Name of the EKS cluster (used for resource naming)"
  type        = string
}

variable "create_s3_bucket" {
  description = "Whether to create a new S3 bucket for storage"
  type        = bool
  default     = false
}

variable "notifications_enabled" {
  description = "Whether to create SQS queue for notifications"
  type        = bool
  default     = false
}

variable "existing_sns_topic_arn" {
  description = "ARN of existing SNS topic to subscribe SQS to (required if notifications_enabled=true and create_s3_bucket=false)"
  type        = string
  default     = ""

  validation {
    condition     = var.existing_sns_topic_arn == "" || can(regex("^arn:aws:sns:[a-z0-9-]+:[0-9]+:.+$", var.existing_sns_topic_arn))
    error_message = "existing_sns_topic_arn must be a valid SNS topic ARN (e.g., arn:aws:sns:us-west-2:123456789012:topic-name)"
  }
}

variable "bucket_name_prefix" {
  description = "Prefix for the S3 bucket name. Bucket name = {bucket_name_prefix}{cluster_name}-s3"
  type        = string
  default     = "dante-"
}

variable "tags" {
  description = "Tags to apply to all resources"
  type        = map(string)
  default     = {}
}
