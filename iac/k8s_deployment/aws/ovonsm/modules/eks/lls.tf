# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# =============================================================================
# LLS (Low Latency Streaming) VM Operator IAM Resources
# =============================================================================
# This file contains IAM resources for the GVO (Generic VM Operator) which
# manages AWS resources for LLS. The operator uses IRSA (IAM Roles for Service
# Accounts) to assume this role, preventing privilege escalation through the
# instance metadata service.
#
# Security Note: This role is separate from the EKS node role to follow the
# principle of least privilege and prevent all pods from accessing these
# powerful AWS permissions via the instance metadata service.
# =============================================================================

# Dedicated IAM Role for GVO Operator
# This role can ONLY be assumed by the specific service account via IRSA
resource "aws_iam_role" "gvo_role" {
  count = var.enable_lls_vm_operator_policy ? 1 : 0
  name  = "${local.cluster_name}-gvo-operator"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Action = "sts:AssumeRoleWithWebIdentity"
        Effect = "Allow"
        Principal = {
          Federated = aws_iam_openid_connect_provider.cluster.arn
        }
        Condition = {
          StringEquals = {
            # Allow either service account name used by the chart
            "${replace(aws_iam_openid_connect_provider.cluster.url, "https://", "")}:sub" = [
              "system:serviceaccount:rp-vm-operator:sidecar-sa",
              "system:serviceaccount:rp-vm-operator:sidecar-serviceaccount"
            ]
            "${replace(aws_iam_openid_connect_provider.cluster.url, "https://", "")}:aud" = "sts.amazonaws.com"
          }
        }
      }
    ]
  })

  tags = var.tags
}

# Dedicated IAM role and instance profile for VMs launched by the operator
resource "aws_iam_role" "lls_vm_instance_role" {
  name = "${local.cluster_name}-lls-vm-instance-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRole"
      Principal = { Service = "ec2.amazonaws.com" }
    }]
  })

  tags = var.tags
}

resource "aws_iam_instance_profile" "lls_vm_instance_profile" {
  count = var.enable_lls_vm_operator_policy ? 1 : 0
  name  = "${local.cluster_name}-lls-vm-instance-profile"
  role  = aws_iam_role.lls_vm_instance_role.name
}

# IAM Policy for LLS VM Operator (IRSA) - includes DescribeImages and PassRole to dedicated VM role
locals {
  lls_vm_operator_statements = concat([
    {
      Sid    = "EC2InstancesCRUD"
      Effect = "Allow"
      Action = [
        "ec2:RunInstances",
        "ec2:TerminateInstances",
        "ec2:StartInstances",
        "ec2:StopInstances",
        "ec2:RebootInstances",
        "ec2:DescribeInstances",
        "ec2:DescribeInstanceStatus",
        "ec2:DescribeImages",
        "ec2:CreateTags",
        "ec2:DeleteTags"
      ]
      Resource = "*"
    },
    {
      Sid    = "SecurityGroupsCRUDAndNetworking"
      Effect = "Allow"
      Action = [
        "ec2:CreateSecurityGroup",
        "ec2:DeleteSecurityGroup",
        "ec2:AuthorizeSecurityGroupIngress",
        "ec2:AuthorizeSecurityGroupEgress",
        "ec2:RevokeSecurityGroupIngress",
        "ec2:RevokeSecurityGroupEgress",
        "ec2:DescribeSecurityGroups",
        "ec2:DescribeVpcs",
        "ec2:DescribeSubnets",
        "ec2:CreateTags",
        "ec2:DeleteTags"
      ]
      Resource = "*"
    },
    {
      Sid    = "NLBAndTargetGroupsCRUD"
      Effect = "Allow"
      Action = [
        "elasticloadbalancing:CreateLoadBalancer",
        "elasticloadbalancing:DeleteLoadBalancer",
        "elasticloadbalancing:DescribeLoadBalancers",
        "elasticloadbalancing:ModifyLoadBalancerAttributes",
        "elasticloadbalancing:SetSubnets",
        "elasticloadbalancing:SetIpAddressType",
        "elasticloadbalancing:DescribeLoadBalancerAttributes",
        "elasticloadbalancing:DescribeAccountLimits",
        "elasticloadbalancing:AddTags",
        "elasticloadbalancing:RemoveTags",
        "elasticloadbalancing:DescribeTags",
        "elasticloadbalancing:CreateListener",
        "elasticloadbalancing:DeleteListener",
        "elasticloadbalancing:ModifyListener",
        "elasticloadbalancing:DescribeListeners",
        "elasticloadbalancing:CreateTargetGroup",
        "elasticloadbalancing:DeleteTargetGroup",
        "elasticloadbalancing:ModifyTargetGroup",
        "elasticloadbalancing:ModifyTargetGroupAttributes",
        "elasticloadbalancing:DescribeTargetGroups",
        "elasticloadbalancing:RegisterTargets",
        "elasticloadbalancing:DeregisterTargets",
        "elasticloadbalancing:DescribeTargetHealth"
      ]
      Resource = "*"
    },
    {
      Sid      = "AllowPassRoleForVMInstanceRole"
      Effect   = "Allow"
      Action   = "iam:PassRole"
      Resource = aws_iam_role.lls_vm_instance_role.arn
      Condition = {
        StringEquals = { "iam:PassedToService" = "ec2.amazonaws.com" }
      }
    },
    {
      Sid    = "AllowInstanceProfileOperations"
      Effect = "Allow"
      Action = [
        "iam:GetInstanceProfile",
        "iam:ListInstanceProfiles"
      ]
      Resource = "*"
    }
    ], var.lls_allow_passrole_on_node_role ? [{
      Sid      = "AllowPassRoleForEKSNodeRole"
      Effect   = "Allow"
      Action   = "iam:PassRole"
      Resource = aws_iam_role.eks_node.arn
      Condition = {
        StringEquals = { "iam:PassedToService" = "ec2.amazonaws.com" }
      }
  }] : [])
}

resource "aws_iam_policy" "lls_vm_operator" {
  count       = var.enable_lls_vm_operator_policy ? 1 : 0
  name        = "${local.cluster_name}-lls-vm-operator-policy"
  description = "Permissions for LLS VM operator to manage EC2 instances, security groups, NLBs, and pass dedicated VM role"

  policy = jsonencode({
    Version   = "2012-10-17",
    Statement = local.lls_vm_operator_statements
  })

  tags = var.tags
}

# Attach Policy to GVO Role
resource "aws_iam_role_policy_attachment" "gvo_policy_attachment" {
  count      = var.enable_lls_vm_operator_policy ? 1 : 0
  policy_arn = aws_iam_policy.lls_vm_operator[0].arn
  role       = aws_iam_role.gvo_role[0].name
}

