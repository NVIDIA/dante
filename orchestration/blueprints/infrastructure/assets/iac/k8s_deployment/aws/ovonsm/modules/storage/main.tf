# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# =============================================================================
# Storage Service IAM Resources
# =============================================================================
# This module creates IAM resources for the storage-service to access S3 data
# using IRSA (IAM Roles for Service Accounts) with role chaining.
#
# Architecture:
# 1. Base Role: Assumed by the storage-service pod via IRSA. This role has
#    permission to assume the Access Role.
# 2. Access Role: The actual role with S3 permissions. The storage-service
#    assumes this role using the Base Role credentials.
#
# This two-role pattern provides:
# - Fine-grained access control per bucket/endpoint
# - Session duration control
# - External ID support for additional security
# =============================================================================

locals {
  base_role_name   = "${var.cluster_name}-storage-service-base"
  access_role_name = "${var.cluster_name}-storage-service-access"
}

# =============================================================================
# Base Role (IRSA)
# =============================================================================
# This role is assumed directly by the pod via IRSA/Web Identity.
# It only has permission to assume the Access Role.

resource "aws_iam_role" "storage_service_base" {
  name = local.base_role_name

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Principal = {
          Federated = var.oidc_provider_arn
        }
        Action = "sts:AssumeRoleWithWebIdentity"
        Condition = {
          StringEquals = {
            "${replace(var.oidc_provider_url, "https://", "")}:sub" = "system:serviceaccount:${var.namespace}:${var.service_account_name}"
            "${replace(var.oidc_provider_url, "https://", "")}:aud" = "sts.amazonaws.com"
          }
        }
      }
    ]
  })

  tags = merge(var.tags, {
    Purpose = "storage-service-irsa-base"
  })
}

# Policy allowing the base role to assume the access role
resource "aws_iam_policy" "storage_service_assume_access" {
  name        = "${var.cluster_name}-storage-service-assume-access"
  description = "Allows the storage-service base role to assume the access role"

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = "sts:AssumeRole"
        Resource = aws_iam_role.storage_service_access.arn
      }
    ]
  })

  tags = var.tags
}

resource "aws_iam_role_policy_attachment" "storage_service_assume_access" {
  role       = aws_iam_role.storage_service_base.name
  policy_arn = aws_iam_policy.storage_service_assume_access.arn
}

# =============================================================================
# Access Role (Data Access)
# =============================================================================
# This role is assumed by the storage-service (via the base role) to access S3.
# It has the actual S3 permissions and configurable session duration.

resource "aws_iam_role" "storage_service_access" {
  name                 = local.access_role_name
  max_session_duration = var.access_role_max_session_duration

  # Allow the base role to assume this role
  # Optional external ID for additional security
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = concat([
      {
        Effect = "Allow"
        Principal = {
          AWS = aws_iam_role.storage_service_base.arn
        }
        Action = "sts:AssumeRole"
        Condition = var.external_id != "" ? {
          StringEquals = {
            "sts:ExternalId" = var.external_id
          }
        } : {}
      }
    ])
  })

  tags = merge(var.tags, {
    Purpose = "storage-service-data-access"
  })
}

# S3 access policy for the access role
resource "aws_iam_policy" "storage_service_s3_access" {
  name        = "${var.cluster_name}-storage-service-s3-access"
  description = "S3 access permissions for storage-service"

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid    = "S3BucketAccess"
        Effect = "Allow"
        Action = [
          "s3:GetObject",
          "s3:ListBucket",
          "s3:GetBucketLocation",
          "s3:GetObjectAttributes",
          "s3:GetObjectVersion",
          "s3:ListBucketVersions"
        ]
        Resource = length(var.s3_bucket_arns) > 0 ? concat(
          var.s3_bucket_arns,
          [for arn in var.s3_bucket_arns : "${arn}/*"]
        ) : ["*"]
      }
    ]
  })

  tags = var.tags
}

resource "aws_iam_role_policy_attachment" "storage_service_s3_access" {
  role       = aws_iam_role.storage_service_access.name
  policy_arn = aws_iam_policy.storage_service_s3_access.arn
}
