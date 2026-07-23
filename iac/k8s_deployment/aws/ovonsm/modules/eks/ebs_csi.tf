# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# EBS CSI Driver IAM Policy
resource "aws_iam_policy" "ebs_csi_policy" {
  count       = var.enable_ebs_csi_driver ? 1 : 0
  name        = "${local.cluster_name}-ebs-csi-policy-${random_string.suffix.result}"
  description = "Policy for EBS CSI Driver"

  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Action = [
          "ec2:AttachVolume",
          "ec2:CreateSnapshot",
          "ec2:CreateTags",
          "ec2:CreateVolume",
          "ec2:DeleteSnapshot",
          "ec2:DeleteTags",
          "ec2:DeleteVolume",
          "ec2:DescribeInstances",
          "ec2:DescribeSnapshots",
          "ec2:DescribeTags",
          "ec2:DescribeVolumes",
          "ec2:DetachVolume",
          "ec2:ModifyVolume"
        ]
        Resource = [
          "arn:aws:ec2:*:${data.aws_caller_identity.current.account_id}:volume/*",
          "arn:aws:ec2:*:${data.aws_caller_identity.current.account_id}:instance/*",
          "arn:aws:ec2:*:${data.aws_caller_identity.current.account_id}:snapshot/*"
        ]
      }
    ]
  })

  tags = var.tags
}

# Generate a random suffix for unique names
resource "random_string" "suffix" {
  length  = 8
  special = false
  upper   = false
}

# Attach EBS CSI policy to node role
resource "aws_iam_role_policy_attachment" "ebs_csi_policy" {
  count      = var.enable_ebs_csi_driver ? 1 : 0
  policy_arn = aws_iam_policy.ebs_csi_policy[0].arn
  role       = aws_iam_role.eks_node.name
}

# EBS CSI Driver IAM Role
resource "aws_iam_role" "ebs_csi_driver" {
  count = var.enable_ebs_csi_driver ? 1 : 0
  name  = "${local.cluster_name}-ebs-csi-driver-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Principal = {
          Federated = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:oidc-provider/${replace(aws_eks_cluster.main.identity[0].oidc[0].issuer, "https://", "")}"
        }
        Action = "sts:AssumeRoleWithWebIdentity"
        Condition = {
          StringEquals = {
            "${replace(aws_eks_cluster.main.identity[0].oidc[0].issuer, "https://", "")}:sub" : "system:serviceaccount:kube-system:ebs-csi-controller-sa"
          }
        }
      }
    ]
  })

  depends_on = [aws_iam_openid_connect_provider.cluster]
}

# EBS CSI Driver Policy
resource "aws_iam_role_policy_attachment" "ebs_csi_driver_policy" {
  count      = var.enable_ebs_csi_driver ? 1 : 0
  policy_arn = "arn:aws:iam::aws:policy/service-role/AmazonEBSCSIDriverPolicy"
  role       = aws_iam_role.ebs_csi_driver[0].name
}

# EBS CSI Driver Service Account
resource "kubernetes_service_account" "ebs_csi_controller" {
  count = var.enable_ebs_csi_driver ? 1 : 0

  metadata {
    name      = "ebs-csi-controller-sa"
    namespace = "kube-system"
    annotations = {
      "eks.amazonaws.com/role-arn" = aws_iam_role.ebs_csi_driver[0].arn
    }
  }

  depends_on = [
    aws_iam_role.ebs_csi_driver,
    aws_iam_role_policy_attachment.ebs_csi_driver_policy
  ]
}

# EBS CSI Driver Addon
resource "aws_eks_addon" "ebs_csi_driver" {
  count                    = var.enable_ebs_csi_driver ? 1 : 0
  cluster_name             = aws_eks_cluster.main.name
  addon_name               = "aws-ebs-csi-driver"
  service_account_role_arn = aws_iam_role.ebs_csi_driver[0].arn

  depends_on = [
    kubernetes_config_map.aws_auth,
    kubernetes_service_account.ebs_csi_controller,
    aws_iam_role_policy_attachment.ebs_csi_driver_policy,
    aws_eks_cluster.main
  ]
}

# Add a delay to allow the cluster to be fully ready
resource "time_sleep" "wait_for_cluster" {
  count           = var.enable_ebs_csi_driver ? 1 : 0
  depends_on      = [aws_eks_addon.ebs_csi_driver]
  create_duration = "180s" # Increased to 120s to ensure EBS CSI driver is fully ready
}

# GP3 StorageClass - Create as default storage class
resource "kubernetes_storage_class" "gp3" {
  count = var.enable_ebs_csi_driver ? 1 : 0

  metadata {
    name = "gp3"
    annotations = {
      "storageclass.kubernetes.io/is-default-class" = "true"
    }
  }
  storage_provisioner = "ebs.csi.aws.com"
  parameters = {
    type       = "gp3"
    iops       = "3000"
    throughput = "125"
  }
  volume_binding_mode = "WaitForFirstConsumer"
  reclaim_policy      = "Delete"

  depends_on = [time_sleep.wait_for_cluster]
}
