# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# =============================================================================
# RPVM (Remote Physical Virtual Machine) Node Group Configuration
# =============================================================================
# This file contains resources for a dedicated node group for RPVM workloads.
# These nodes are tainted to prevent regular application pods from being
# scheduled on them. Only pods with the appropriate toleration can run here.
# =============================================================================

# RPVM Node Launch Template
resource "aws_launch_template" "rpvm_node" {
  count         = var.enable_rpvm_nodes ? 1 : 0
  name_prefix   = "${local.cluster_name}-rpvm-node-"
  image_id      = var.node_ami_id != null ? var.node_ami_id : data.aws_ami.eks_optimized.id
  instance_type = var.rpvm_node_group_instance_type
  key_name      = local.ssh_key_name

  network_interfaces {
    associate_public_ip_address = false
    security_groups             = [aws_security_group.eks_nodes.id]
  }

  iam_instance_profile {
    name = aws_iam_instance_profile.eks_node.name
  }

  # Enforce IMDSv2 for enhanced security
  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 2 # Allow containers/pods to access IMDS
    instance_metadata_tags      = "disabled"
  }

  # User data with rpvm taint
  user_data = base64encode(templatefile("${path.module}/templates/rpvm-node-userdata.sh", {
    cluster_name                       = local.cluster_name
    aws_region                         = var.region
    cluster_endpoint                   = aws_eks_cluster.main.endpoint
    cluster_certificate_authority_data = aws_eks_cluster.main.certificate_authority[0].data
    dns_cluster_ip                     = local.dns_cluster_ip
    node_labels                        = { "node-group" = "rpvm" }
  }))

  block_device_mappings {
    device_name = "/dev/sda1"
    ebs {
      volume_size           = var.rpvm_node_root_volume_size
      volume_type           = "gp3"
      delete_on_termination = true
      encrypted             = true
    }
  }

  tag_specifications {
    resource_type = "instance"
    tags = merge(var.tags, {
      Name                                          = "${local.cluster_name}-rpvm-node"
      "eks.amazonaws.com/cluster"                   = local.cluster_name
      "kubernetes.io/cluster/${local.cluster_name}" = "owned"
      "NodeType"                                    = "rpvm"
      "node-group"                                  = "rpvm"
    })
  }

  lifecycle {
    create_before_destroy = true
  }

  depends_on = [
    aws_eks_cluster.main,
    aws_iam_role_policy_attachment.eks_worker_node_policy,
    aws_iam_role_policy_attachment.eks_cni_policy,
    aws_iam_role_policy_attachment.ecr_read_only
  ]
}

# RPVM Node Autoscaling Group
resource "aws_autoscaling_group" "rpvm_node" {
  count               = var.enable_rpvm_nodes ? 1 : 0
  name                = "${local.cluster_name}-rpvm-node"
  desired_capacity    = var.rpvm_node_group_desired_capacity
  max_size            = var.rpvm_node_group_max_capacity
  min_size            = var.rpvm_node_group_min_capacity
  target_group_arns   = []
  vpc_zone_identifier = local.filtered_node_subnet_ids
  force_delete        = true

  launch_template {
    id      = aws_launch_template.rpvm_node[0].id
    version = "$Latest"
  }

  tag {
    key                 = "Name"
    value               = "${local.cluster_name}-rpvm-node"
    propagate_at_launch = true
  }

  tag {
    key                 = "Environment"
    value               = "production"
    propagate_at_launch = true
  }

  tag {
    key                 = "kubernetes.io/cluster/${local.cluster_name}"
    value               = "owned"
    propagate_at_launch = true
  }

  tag {
    key                 = "NodeType"
    value               = "rpvm"
    propagate_at_launch = true
  }

  tag {
    key                 = "node-group"
    value               = "rpvm"
    propagate_at_launch = true
  }

  tag {
    key                 = "node.kubernetes.io/instance-type"
    value               = var.rpvm_node_group_instance_type
    propagate_at_launch = true
  }

  depends_on = [aws_eks_cluster.main]

  lifecycle {
    create_before_destroy = true
  }
}

# =============================================================================
# Elastic IPs for RPVM Nodes
# =============================================================================
# Create a pool of EIPs for RPVM nodes. These can be associated with instances
# either via user-data scripts or external automation.
# =============================================================================

# Create EIPs for RPVM nodes
# These are standard (public IPv4) Elastic IPs
resource "aws_eip" "rpvm_node" {
  count = var.enable_rpvm_nodes ? var.rpvm_node_group_max_capacity : 0

  tags = merge(var.tags, {
    Name                                          = "${local.cluster_name}-rpvm-node-eip-${count.index + 1}"
    "kubernetes.io/cluster/${local.cluster_name}" = "owned"
    "NodeType"                                    = "rpvm"
    "node-group"                                  = "rpvm"
    "eip-index"                                   = tostring(count.index + 1)
  })

  lifecycle {
    create_before_destroy = true
  }
}

# Local value to create list of EIP details
locals {
  rpvm_eip_details = var.enable_rpvm_nodes ? [
    for i, eip in aws_eip.rpvm_node : {
      allocation_id = eip.id
      public_ip     = eip.public_ip
      index         = i + 1
      tags = {
        Name       = "${local.cluster_name}-rpvm-node-eip-${i + 1}"
        node-group = "rpvm"
      }
    }
  ] : []
}
