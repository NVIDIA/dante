# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

output "bucket_names" {
  description = "Names of the created S3 buckets"
  value       = { for name, bucket in aws_s3_bucket.buckets : name => bucket.bucket }
}

output "bucket_arns" {
  description = "ARNs of the created S3 buckets"
  value       = { for name, bucket in aws_s3_bucket.buckets : name => bucket.arn }
}

output "bucket_ids" {
  description = "IDs of the created S3 buckets"
  value       = { for name, bucket in aws_s3_bucket.buckets : name => bucket.id }
}

output "bucket_regions" {
  description = "Regions of the created S3 buckets"
  value       = { for name, bucket in aws_s3_bucket.buckets : name => bucket.region }
}
