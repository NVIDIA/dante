# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Create S3 buckets
resource "aws_s3_bucket" "buckets" {
  for_each = var.buckets

  bucket = each.value.bucket_name

  tags = merge(var.tags, each.value.tags, {
    Name        = each.value.bucket_name
    Environment = var.environment
    Project     = var.project_name
  })
}

# Enable versioning for buckets
resource "aws_s3_bucket_versioning" "versioning" {
  for_each = {
    for name, config in var.buckets : name => config
    if config.versioning_enabled
  }

  bucket = aws_s3_bucket.buckets[each.key].id
  versioning_configuration {
    status = "Enabled"
  }
}

# Enable server-side encryption
resource "aws_s3_bucket_server_side_encryption_configuration" "encryption" {
  for_each = {
    for name, config in var.buckets : name => config
    if config.encryption_enabled
  }

  bucket = aws_s3_bucket.buckets[each.key].id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

# Configure public access block
resource "aws_s3_bucket_public_access_block" "public_access_block" {
  for_each = var.buckets

  bucket = aws_s3_bucket.buckets[each.key].id

  block_public_acls       = each.value.public_access_block.block_public_acls
  block_public_policy     = each.value.public_access_block.block_public_policy
  ignore_public_acls      = each.value.public_access_block.ignore_public_acls
  restrict_public_buckets = each.value.public_access_block.restrict_public_buckets
}
