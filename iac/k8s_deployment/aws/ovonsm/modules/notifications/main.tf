# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# =============================================================================
# Notifications Infrastructure Module
# =============================================================================
# This module creates optional S3 bucket and/or SQS queue for storage event
# notifications.
#
# Two independent controls:
# - create_s3_bucket: Creates an S3 bucket (useful for storage even without notifications)
# - notifications_enabled: Creates SQS queue for event notifications
#
# When both are enabled, the SQS queue receives events directly from S3.
# When only notifications_enabled is true, SQS subscribes to an existing SNS topic.
# =============================================================================

locals {
  sqs_queue_name = "dante-${var.cluster_name}-events"
  s3_bucket_name = "${var.bucket_name_prefix}${var.cluster_name}-s3"

  # Determine SQS event source type
  use_sns_subscription = var.notifications_enabled && !var.create_s3_bucket
  use_s3_notifications = var.notifications_enabled && var.create_s3_bucket
}

# =============================================================================
# S3 Bucket (created when create_s3_bucket=true, regardless of notifications)
# =============================================================================

resource "aws_s3_bucket" "notifications" {
  count  = var.create_s3_bucket ? 1 : 0
  bucket = local.s3_bucket_name

  # Allow Terraform to delete bucket even if it contains objects/versions
  # This is needed because versioning is enabled, and without this flag,
  # Terraform cannot delete a non-empty bucket during destroy
  force_destroy = true

  tags = merge(var.tags, {
    Name    = local.s3_bucket_name
    Cluster = var.cluster_name
    Purpose = "storage-bucket"
  })
}

resource "aws_s3_bucket_versioning" "notifications" {
  count  = var.create_s3_bucket ? 1 : 0
  bucket = aws_s3_bucket.notifications[0].id
  versioning_configuration {
    status = "Enabled"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "notifications" {
  count  = var.create_s3_bucket ? 1 : 0
  bucket = aws_s3_bucket.notifications[0].id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "AES256"
    }
  }
}

resource "aws_s3_bucket_public_access_block" "notifications" {
  count  = var.create_s3_bucket ? 1 : 0
  bucket = aws_s3_bucket.notifications[0].id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# =============================================================================
# SQS Queue (created only when notifications_enabled=true)
# =============================================================================

resource "aws_sqs_queue" "notifications" {
  count = var.notifications_enabled ? 1 : 0
  name  = local.sqs_queue_name

  # Allow 5 minutes for processing
  visibility_timeout_seconds = 300
  message_retention_seconds  = 1209600 # 14 days

  # Enable server-side encryption
  sqs_managed_sse_enabled = true

  tags = merge(var.tags, {
    Name    = local.sqs_queue_name
    Cluster = var.cluster_name
    Purpose = "storage-event-notifications"
  })
}

# =============================================================================
# SNS Subscription (when notifications_enabled=true AND create_s3_bucket=false)
# =============================================================================
# Subscribe SQS to an existing SNS topic

resource "aws_sns_topic_subscription" "sqs" {
  count     = local.use_sns_subscription ? 1 : 0
  topic_arn = var.existing_sns_topic_arn
  protocol  = "sqs"
  endpoint  = aws_sqs_queue.notifications[0].arn

  # Enable raw message delivery so S3 events are delivered directly without SNS envelope
  # Without this, messages are wrapped: {"Type":"Notification","Message":"{\"Records\":[...]}"}
  # With this enabled, messages come through as: {"Records":[...]}
  # The storage-service expects the raw S3 event format with Records at the top level
  raw_message_delivery = true

  lifecycle {
    precondition {
      condition     = var.existing_sns_topic_arn != ""
      error_message = "existing_sns_topic_arn must be provided when notifications_enabled=true and create_s3_bucket=false"
    }
  }
}

# SQS policy to allow SNS to send messages
resource "aws_sqs_queue_policy" "sns_to_sqs" {
  count     = local.use_sns_subscription ? 1 : 0
  queue_url = aws_sqs_queue.notifications[0].id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "AllowSNSToSendMessage"
      Effect    = "Allow"
      Principal = { Service = "sns.amazonaws.com" }
      Action    = "sqs:SendMessage"
      Resource  = aws_sqs_queue.notifications[0].arn
      Condition = {
        ArnEquals = { "aws:SourceArn" = var.existing_sns_topic_arn }
      }
    }]
  })
}

# =============================================================================
# S3 to SQS Notifications (when both create_s3_bucket=true AND notifications_enabled=true)
# =============================================================================

# SQS policy to allow S3 to send messages
resource "aws_sqs_queue_policy" "s3_to_sqs" {
  count     = local.use_s3_notifications ? 1 : 0
  queue_url = aws_sqs_queue.notifications[0].id

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "AllowS3ToSendMessage"
      Effect    = "Allow"
      Principal = { Service = "s3.amazonaws.com" }
      Action    = "sqs:SendMessage"
      Resource  = aws_sqs_queue.notifications[0].arn
      Condition = {
        ArnEquals = { "aws:SourceArn" = aws_s3_bucket.notifications[0].arn }
      }
    }]
  })
}

# S3 bucket notification to SQS
resource "aws_s3_bucket_notification" "notifications" {
  count  = local.use_s3_notifications ? 1 : 0
  bucket = aws_s3_bucket.notifications[0].id

  queue {
    queue_arn = aws_sqs_queue.notifications[0].arn
    events    = ["s3:ObjectCreated:*", "s3:ObjectRemoved:*"]
  }

  depends_on = [aws_sqs_queue_policy.s3_to_sqs]
}
