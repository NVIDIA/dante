# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# EBS Storage Class
resource "kubernetes_storage_class" "ebs" {
  count = var.enable_ebs_csi_driver ? 1 : 0

  metadata {
    name = "ebs-sc"
    annotations = {
      "storageclass.kubernetes.io/is-default-class" = "true"
    }
  }

  storage_provisioner    = "ebs.csi.aws.com"
  reclaim_policy         = "Delete"
  volume_binding_mode    = "WaitForFirstConsumer"
  allow_volume_expansion = true

  parameters = {
    type      = "gp3"
    encrypted = "true"
  }

  depends_on = [
    aws_eks_addon.ebs_csi_driver
  ]
}

# EBS Storage Class for High Performance
resource "kubernetes_storage_class" "ebs_high_perf" {
  count = var.enable_ebs_csi_driver ? 1 : 0

  metadata {
    name = "ebs-high-perf"
  }

  storage_provisioner    = "ebs.csi.aws.com"
  reclaim_policy         = "Delete"
  volume_binding_mode    = "WaitForFirstConsumer"
  allow_volume_expansion = true

  parameters = {
    type      = "io2"
    iops      = "4000"
    encrypted = "true"
  }

  depends_on = [
    aws_eks_addon.ebs_csi_driver
  ]
}

# EBS Storage Class for Cold Storage
resource "kubernetes_storage_class" "ebs_cold" {
  count = var.enable_ebs_csi_driver ? 1 : 0

  metadata {
    name = "ebs-cold"
  }

  storage_provisioner    = "ebs.csi.aws.com"
  reclaim_policy         = "Retain"
  volume_binding_mode    = "WaitForFirstConsumer"
  allow_volume_expansion = true

  parameters = {
    type      = "sc1"
    encrypted = "true"
  }

  depends_on = [
    aws_eks_addon.ebs_csi_driver
  ]
} 
