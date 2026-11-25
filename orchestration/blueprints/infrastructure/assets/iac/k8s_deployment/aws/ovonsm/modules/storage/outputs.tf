# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# =============================================================================
# Storage Module Outputs
# =============================================================================

output "base_role_arn" {
  description = "ARN of the storage service base role (for IRSA annotation)"
  value       = aws_iam_role.storage_service_base.arn
}

output "base_role_name" {
  description = "Name of the storage service base role"
  value       = aws_iam_role.storage_service_base.name
}

output "access_role_arn" {
  description = "ARN of the storage service access role (for AssumeRole)"
  value       = aws_iam_role.storage_service_access.arn
}

output "access_role_name" {
  description = "Name of the storage service access role"
  value       = aws_iam_role.storage_service_access.name
}

output "access_role_max_session_duration" {
  description = "Maximum session duration for the access role in seconds"
  value       = aws_iam_role.storage_service_access.max_session_duration
}

output "external_id" {
  description = "External ID configured for the access role (empty if not set)"
  value       = var.external_id
}
