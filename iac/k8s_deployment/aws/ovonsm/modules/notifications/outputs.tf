# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# =============================================================================
# Notifications Module Outputs
# =============================================================================

# S3 Bucket outputs (available when create_s3_bucket=true)
output "s3_bucket_name" {
  description = "Name of the S3 bucket (only if create_s3_bucket=true)"
  value       = var.create_s3_bucket ? aws_s3_bucket.notifications[0].id : ""
}

output "s3_bucket_arn" {
  description = "ARN of the S3 bucket (only if create_s3_bucket=true)"
  value       = var.create_s3_bucket ? aws_s3_bucket.notifications[0].arn : ""
}

# SQS Queue outputs (available when notifications_enabled=true)
output "sqs_queue_url" {
  description = "URL of the SQS queue for storage events (only if notifications_enabled=true)"
  value       = var.notifications_enabled ? aws_sqs_queue.notifications[0].url : ""
}

output "sqs_queue_arn" {
  description = "ARN of the SQS queue (only if notifications_enabled=true)"
  value       = var.notifications_enabled ? aws_sqs_queue.notifications[0].arn : ""
}

output "sqs_queue_name" {
  description = "Name of the SQS queue (only if notifications_enabled=true)"
  value       = var.notifications_enabled ? aws_sqs_queue.notifications[0].name : ""
}
