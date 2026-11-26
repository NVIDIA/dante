# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Network Load Balancer for LLS UDP traffic
resource "aws_lb" "lls_nlb" {
  name               = "${var.cluster_name}-lls-nlb"
  load_balancer_type = "network"
  internal           = false
  subnets            = var.subnet_ids

  enable_deletion_protection       = false
  enable_cross_zone_load_balancing = true

  tags = merge(
    var.tags,
    {
      Name          = "${var.cluster_name}-lls-nlb"
      ResourceOwner = var.resource_owner
      ClusterName   = var.cluster_name
      Purpose       = "LLS UDP Traffic"
    }
  )
}

# Target Group for UDP traffic
resource "aws_lb_target_group" "lls_udp_tg" {
  name     = "${var.cluster_name}-lls-udp-tg"
  port     = var.listener_port
  protocol = "UDP"
  vpc_id   = var.vpc_id

  health_check {
    enabled             = true
    protocol            = "TCP"
    port                = "traffic-port"
    healthy_threshold   = 3
    unhealthy_threshold = 3
    interval            = 30
  }

  deregistration_delay = 300

  tags = merge(
    var.tags,
    {
      Name          = "${var.cluster_name}-lls-udp-tg"
      ResourceOwner = var.resource_owner
      ClusterName   = var.cluster_name
      Purpose       = "LLS UDP Target Group"
    }
  )
}

# Listener for UDP traffic
resource "aws_lb_listener" "lls_udp_listener" {
  load_balancer_arn = aws_lb.lls_nlb.arn
  port              = var.listener_port
  protocol          = "UDP"

  default_action {
    type             = "forward"
    target_group_arn = aws_lb_target_group.lls_udp_tg.arn
  }

  tags = merge(
    var.tags,
    {
      Name          = "${var.cluster_name}-lls-udp-listener"
      ResourceOwner = var.resource_owner
      ClusterName   = var.cluster_name
    }
  )
}
