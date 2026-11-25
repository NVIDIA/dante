# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

output "cluster_name" {
  description = "Name of the EKS cluster"
  value       = module.eks.cluster_name
}

output "node_group_capacity_reservation_group_arns" {
  description = "Map of node group names to supplied capacity reservation group ARNs"
  value       = module.eks.node_group_capacity_reservation_group_arns
}

output "region" {
  description = "AWS region where the cluster is deployed"
  value       = var.region
}

output "cluster_endpoint" {
  description = "Endpoint for the EKS cluster"
  value       = module.eks.cluster_endpoint
}

output "cluster_security_group_id" {
  description = "Security group ID attached to the EKS cluster"
  value       = module.eks.cluster_security_group_id
}

output "node_security_group_id" {
  description = "Security group ID attached to the EKS nodes"
  value       = module.eks.node_security_group_id
}

output "cluster_iam_role_arn" {
  description = "IAM role ARN of the EKS cluster"
  value       = module.eks.cluster_iam_role_arn
}

output "node_iam_role_arn" {
  description = "IAM role ARN of the EKS nodes"
  value       = module.eks.node_iam_role_arn
}

output "lls_vm_operator_role_arn" {
  description = "IAM role ARN for LLS VM operator (GVO)"
  value       = module.eks.lls_vm_operator_role_arn
}

output "ebs_csi_role_arn" {
  description = "IAM role ARN for the EBS CSI driver"
  value       = module.eks.ebs_csi_role_arn
}

# S3 Module Outputs
output "s3_bucket_names" {
  description = "Names of the created S3 buckets"
  value       = var.create_s3_buckets ? module.s3[0].bucket_names : {}
}

output "s3_bucket_arns" {
  description = "ARNs of the created S3 buckets"
  value       = var.create_s3_buckets ? module.s3[0].bucket_arns : {}
}

output "s3_bucket_ids" {
  description = "IDs of the created S3 buckets"
  value       = var.create_s3_buckets ? module.s3[0].bucket_ids : {}
}

# LLS Network Load Balancer Outputs
output "lls_nlb_arn" {
  description = "ARN of the LLS Network Load Balancer"
  value       = var.deploy_lls_nlb ? module.lls_nlb[0].load_balancer_arn : null
}

output "lls_nlb_dns_name" {
  description = "DNS name of the LLS Network Load Balancer"
  value       = var.deploy_lls_nlb ? module.lls_nlb[0].load_balancer_dns_name : null
}

output "lls_target_group_arn" {
  description = "ARN of the LLS UDP target group"
  value       = var.deploy_lls_nlb ? module.lls_nlb[0].target_group_arn : null
}

# AWS Load Balancer Controller Outputs
output "load_balancer_controller_role_arn" {
  description = "IAM role ARN for AWS Load Balancer Controller"
  value       = module.eks.load_balancer_controller_role_arn
}

# RPVM Node Group Outputs
output "rpvm_eip_details" {
  description = "List of maps containing RPVM EIP details (allocation_id, public_ip, index, tags)"
  value       = module.eks.rpvm_eip_details
}

output "rpvm_eip_allocation_ids" {
  description = "List of EIP allocation IDs for RPVM nodes"
  value       = module.eks.rpvm_eip_allocation_ids
}

output "rpvm_eip_public_ips" {
  description = "List of public IP addresses for RPVM nodes"
  value       = module.eks.rpvm_eip_public_ips
}

output "rpvm_node_autoscaling_group_name" {
  description = "Name of the RPVM node autoscaling group"
  value       = module.eks.rpvm_node_autoscaling_group_name
}

output "rpvm_node_launch_template_id" {
  description = "ID of the RPVM node launch template"
  value       = module.eks.rpvm_node_launch_template_id
}

# Subnet Outputs
output "public_subnet_ids" {
  description = "List of public subnet IDs"
  value       = module.eks.public_subnet_ids
}

output "private_subnet_ids" {
  description = "List of private subnet IDs"
  value       = module.eks.private_subnet_ids
}

output "vpc_id" {
  description = "The VPC ID"
  value       = module.eks.vpc_id
}

output "private_subnets_with_azs" {
  description = "List of maps with private subnet IDs and their availability zones"
  value       = module.eks.private_subnets_with_azs
}

output "public_subnets_with_azs" {
  description = "List of maps with public subnet IDs and their availability zones"
  value       = module.eks.public_subnets_with_azs
}

# Storage Service Outputs
output "storage_base_role_arn" {
  description = "ARN of the storage service base role (for IRSA annotation)"
  value       = var.storage.enabled ? module.storage[0].base_role_arn : null
}

output "storage_access_role_arn" {
  description = "ARN of the storage service access role (for AssumeRole)"
  value       = var.storage.enabled ? module.storage[0].access_role_arn : null
}

output "storage_access_role_max_session_duration" {
  description = "Maximum session duration for the storage access role in seconds"
  value       = var.storage.enabled ? module.storage[0].access_role_max_session_duration : null
}

output "storage_external_id" {
  description = "External ID configured for the storage access role"
  value       = var.storage.enabled ? module.storage[0].external_id : null
}

# Notifications Infrastructure Outputs
locals {
  notifications_module_enabled = var.notifications.create_s3_bucket || var.notifications.notifications_enabled
}

output "notifications_sqs_queue_url" {
  description = "URL of the SQS queue for storage events (only if notifications_enabled=true)"
  value       = local.notifications_module_enabled && var.notifications.notifications_enabled ? module.notifications[0].sqs_queue_url : null
}

output "notifications_sqs_queue_arn" {
  description = "ARN of the SQS queue for storage events (only if notifications_enabled=true)"
  value       = local.notifications_module_enabled && var.notifications.notifications_enabled ? module.notifications[0].sqs_queue_arn : null
}

output "notifications_sqs_queue_name" {
  description = "Name of the SQS queue for storage events (only if notifications_enabled=true)"
  value       = local.notifications_module_enabled && var.notifications.notifications_enabled ? module.notifications[0].sqs_queue_name : null
}

output "notifications_s3_bucket_name" {
  description = "Name of the S3 bucket (only if create_s3_bucket=true)"
  value       = local.notifications_module_enabled && var.notifications.create_s3_bucket ? module.notifications[0].s3_bucket_name : null
}

output "notifications_s3_bucket_arn" {
  description = "ARN of the S3 bucket (only if create_s3_bucket=true)"
  value       = local.notifications_module_enabled && var.notifications.create_s3_bucket ? module.notifications[0].s3_bucket_arn : null
}
