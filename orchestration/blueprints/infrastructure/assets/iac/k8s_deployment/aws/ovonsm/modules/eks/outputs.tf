# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

output "cluster_id" {
  description = "The name/id of the EKS cluster"
  value       = aws_eks_cluster.main.id
}

output "cluster_arn" {
  description = "The Amazon Resource Name (ARN) of the cluster"
  value       = aws_eks_cluster.main.arn
}

output "cluster_endpoint" {
  description = "Endpoint for your Kubernetes API server"
  value       = aws_eks_cluster.main.endpoint
}

output "cluster_certificate_authority_data" {
  description = "The base64 encoded certificate data required to communicate with the cluster"
  value       = aws_eks_cluster.main.certificate_authority[0].data
}

output "cluster_name" {
  description = "The name of the EKS cluster"
  value       = aws_eks_cluster.main.name
}

output "cluster_iam_role_name" {
  description = "Name of the IAM role associated with EKS cluster"
  value       = aws_iam_role.eks_cluster.name
}

output "cluster_iam_role_arn" {
  description = "ARN of the IAM role associated with EKS cluster"
  value       = aws_iam_role.eks_cluster.arn
}

output "node_iam_role_name" {
  description = "Name of the IAM role associated with EKS node groups"
  value       = aws_iam_role.eks_node.name
}

output "node_iam_role_arn" {
  description = "ARN of the IAM role associated with EKS node groups"
  value       = aws_iam_role.eks_node.arn
}

output "lls_vm_operator_role_arn" {
  description = "ARN of the IAM role for LLS VM operator (GVO)"
  value       = var.enable_lls_vm_operator_policy ? aws_iam_role.gvo_role[0].arn : null
}

output "lls_vm_instance_role_arn" {
  description = "ARN of the dedicated IAM role used by operator-launched VMs"
  value       = var.enable_lls_vm_operator_policy ? aws_iam_role.lls_vm_instance_role.arn : null
}

output "lls_vm_instance_profile_name" {
  description = "Name of the dedicated instance profile used by operator-launched VMs"
  value       = var.enable_lls_vm_operator_policy ? aws_iam_instance_profile.lls_vm_instance_profile[0].name : null
}

output "node_security_group_id" {
  description = "The ID of the EKS node security group"
  value       = aws_security_group.eks_nodes.id
}

output "cluster_security_group_id" {
  description = "Security group ID attached to the EKS cluster"
  value       = aws_eks_cluster.main.vpc_config[0].cluster_security_group_id
}

output "node_launch_template_ids" {
  description = "The IDs of the node launch templates"
  value       = { for k, v in aws_launch_template.node : k => v.id }
}

output "node_group_capacity_reservation_group_arns" {
  description = "Map of node group names to supplied capacity reservation group ARNs"
  value       = local.node_pool_capacity_reservation_group_arns
}

output "gpu_node_launch_template_id" {
  description = "The ID of the GPU node launch template"
  value       = var.enable_gpu_nodes ? aws_launch_template.gpu_node[0].id : null
}

output "node_autoscaling_group_names" {
  description = "The names of the node autoscaling groups"
  value       = { for k, v in aws_autoscaling_group.node : k => v.name }
}

output "gpu_node_autoscaling_group_name" {
  description = "The name of the GPU node autoscaling group"
  value       = var.enable_gpu_nodes ? aws_autoscaling_group.gpu_node[0].name : null
}

output "rpvm_node_autoscaling_group_name" {
  description = "The name of the RPVM node autoscaling group"
  value       = var.enable_rpvm_nodes ? aws_autoscaling_group.rpvm_node[0].name : null
}

output "rpvm_node_launch_template_id" {
  description = "The ID of the RPVM node launch template"
  value       = var.enable_rpvm_nodes ? aws_launch_template.rpvm_node[0].id : null
}

output "rpvm_eip_details" {
  description = "List of maps containing RPVM node EIP allocation IDs and public IP addresses"
  value       = var.enable_rpvm_nodes ? local.rpvm_eip_details : []
}

output "rpvm_eip_allocation_ids" {
  description = "List of EIP allocation IDs for RPVM nodes"
  value       = var.enable_rpvm_nodes ? [for eip in aws_eip.rpvm_node : eip.id] : []
}

output "rpvm_eip_public_ips" {
  description = "List of public IP addresses for RPVM node EIPs"
  value       = var.enable_rpvm_nodes ? [for eip in aws_eip.rpvm_node : eip.public_ip] : []
}

output "kubeconfig_certificate_authority_data" {
  description = "Base64 encoded certificate data required to communicate with the cluster"
  value       = aws_eks_cluster.main.certificate_authority[0].data
}

output "oidc_provider_arn" {
  description = "The ARN of the OIDC Provider"
  value       = aws_iam_openid_connect_provider.cluster.arn
}

output "oidc_provider_url" {
  description = "The URL of the OIDC Provider"
  value       = aws_iam_openid_connect_provider.cluster.url
}

output "ebs_csi_role_arn" {
  description = "ARN of the IAM role for the EBS CSI driver"
  value       = var.enable_ebs_csi_driver ? aws_iam_role.ebs_csi_driver[0].arn : null
}

output "load_balancer_controller_role_arn" {
  description = "ARN of the IAM role for the AWS Load Balancer Controller"
  value       = aws_iam_role.load_balancer_controller.arn
}

output "cloudwatch_observability_addon_arn" {
  description = "ARN of the Amazon CloudWatch Observability addon"
  value       = var.enable_cloudwatch_observability && var.manage_cloudwatch_addon_in_module ? aws_eks_addon.cloudwatch_observability_v4[0].arn : null
}

output "vpc_id" {
  description = "The ID of the VPC"
  value       = module.vpc.vpc_id
}

output "public_subnet_ids" {
  description = "List of public subnet IDs"
  value       = module.vpc.public_subnet_ids
}

output "private_subnet_ids" {
  description = "List of private subnet IDs"
  value       = module.vpc.private_subnet_ids
}

output "private_subnets_with_azs" {
  description = "List of maps with private subnet IDs and their availability zones"
  value       = module.vpc.private_subnets_with_azs
}

output "public_subnets_with_azs" {
  description = "List of maps with public subnet IDs and their availability zones"
  value       = module.vpc.public_subnets_with_azs
}
