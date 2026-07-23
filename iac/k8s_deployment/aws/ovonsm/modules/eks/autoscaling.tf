# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Enhanced Auto-Scaling Configuration for NVCF BYOC Environment
# This file adds CloudWatch alarms and scaling policies to existing Auto Scaling Groups
# All autoscaling features are conditional on var.enable_autoscaling being set to true

# ========================================
# Main Conditional Wrapper
# ========================================
# All autoscaling resources are only created when enable_autoscaling = true

locals {
  # Only create autoscaling resources when explicitly enabled
  autoscaling_enabled = var.enable_autoscaling
}

# ========================================
# CloudWatch Alarms for Auto-Scaling
# ========================================

# CPU Utilization Alarm for Compute Nodes
resource "aws_cloudwatch_metric_alarm" "compute_cpu_high" {
  for_each = local.autoscaling_enabled && var.compute_autoscaling_enabled ? var.node_pools : {}

  alarm_name          = "${local.cluster_name}-${each.key}-cpu-high"
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = "2"
  metric_name         = "CPUUtilization"
  namespace           = "AWS/EC2"
  period              = "300"
  statistic           = "Average"
  threshold           = var.autoscaling_scale_up_threshold
  alarm_description   = "Scale up if CPU utilization is high"
  alarm_actions       = [aws_autoscaling_policy.compute_scale_up[each.key].arn]

  dimensions = {
    AutoScalingGroupName = aws_autoscaling_group.node[each.key].name
  }

  tags = var.tags
}

resource "aws_cloudwatch_metric_alarm" "compute_cpu_low" {
  for_each = local.autoscaling_enabled && var.compute_autoscaling_enabled ? var.node_pools : {}

  alarm_name          = "${local.cluster_name}-${each.key}-cpu-low"
  comparison_operator = "LessThanThreshold"
  evaluation_periods  = "2"
  metric_name         = "CPUUtilization"
  namespace           = "AWS/EC2"
  period              = "300"
  statistic           = "Average"
  threshold           = var.autoscaling_scale_down_threshold
  alarm_description   = "Scale down if CPU utilization is low"
  alarm_actions       = [aws_autoscaling_policy.compute_scale_down[each.key].arn]

  dimensions = {
    AutoScalingGroupName = aws_autoscaling_group.node[each.key].name
  }

  tags = var.tags
}

# GPU Node Alarms (if GPU auto-scaling is enabled)
resource "aws_cloudwatch_metric_alarm" "gpu_cpu_high" {
  count = local.autoscaling_enabled && var.enable_gpu_nodes && var.gpu_autoscaling_enabled ? 1 : 0

  alarm_name          = "${local.cluster_name}-gpu-cpu-high"
  comparison_operator = "GreaterThanThreshold"
  evaluation_periods  = "2"
  metric_name         = "CPUUtilization"
  namespace           = "AWS/EC2"
  period              = "300"
  statistic           = "Average"
  threshold           = var.autoscaling_scale_up_threshold
  alarm_description   = "Scale up GPU nodes if CPU utilization is high"
  alarm_actions       = [aws_autoscaling_policy.gpu_scale_up[0].arn]

  dimensions = {
    AutoScalingGroupName = aws_autoscaling_group.gpu_node[0].name
  }

  tags = var.tags
}

resource "aws_cloudwatch_metric_alarm" "gpu_cpu_low" {
  count = local.autoscaling_enabled && var.enable_gpu_nodes && var.gpu_autoscaling_enabled ? 1 : 0

  alarm_name          = "${local.cluster_name}-gpu-cpu-low"
  comparison_operator = "LessThanThreshold"
  evaluation_periods  = "2"
  metric_name         = "CPUUtilization"
  namespace           = "AWS/EC2"
  period              = "300"
  statistic           = "Average"
  threshold           = var.autoscaling_scale_down_threshold
  alarm_description   = "Scale down GPU nodes if CPU utilization is low"
  alarm_actions       = [aws_autoscaling_policy.gpu_scale_down[0].arn]

  dimensions = {
    AutoScalingGroupName = aws_autoscaling_group.gpu_node[0].name
  }

  tags = var.tags
}

# ========================================
# Auto Scaling Policies
# ========================================

# Compute Node Scaling Policies
resource "aws_autoscaling_policy" "compute_scale_up" {
  for_each = local.autoscaling_enabled && var.compute_autoscaling_enabled ? var.node_pools : {}

  name                   = "${local.cluster_name}-${each.key}-scale-up"
  scaling_adjustment     = 1
  adjustment_type        = "ChangeInCapacity"
  cooldown               = var.autoscaling_cooldown_period
  autoscaling_group_name = aws_autoscaling_group.node[each.key].name
}

resource "aws_autoscaling_policy" "compute_scale_down" {
  for_each = local.autoscaling_enabled && var.compute_autoscaling_enabled ? var.node_pools : {}

  name                   = "${local.cluster_name}-${each.key}-scale-down"
  scaling_adjustment     = -1
  adjustment_type        = "ChangeInCapacity"
  cooldown               = var.autoscaling_cooldown_period
  autoscaling_group_name = aws_autoscaling_group.node[each.key].name
}

# GPU Node Scaling Policies
resource "aws_autoscaling_policy" "gpu_scale_up" {
  count = local.autoscaling_enabled && var.enable_gpu_nodes && var.gpu_autoscaling_enabled ? 1 : 0

  name                   = "${local.cluster_name}-gpu-scale-up"
  scaling_adjustment     = 1
  adjustment_type        = "ChangeInCapacity"
  cooldown               = var.autoscaling_cooldown_period
  autoscaling_group_name = aws_autoscaling_group.gpu_node[0].name
}

resource "aws_autoscaling_policy" "gpu_scale_down" {
  count = local.autoscaling_enabled && var.enable_gpu_nodes && var.gpu_autoscaling_enabled ? 1 : 0

  name                   = "${local.cluster_name}-gpu-scale-down"
  scaling_adjustment     = -1
  adjustment_type        = "ChangeInCapacity"
  cooldown               = var.autoscaling_cooldown_period
  autoscaling_group_name = aws_autoscaling_group.gpu_node[0].name
}

# ========================================
# SNS Topic for Auto-Scaling Notifications (Optional)
# ========================================

resource "aws_sns_topic" "autoscaling_notifications" {
  count = local.autoscaling_enabled && var.autoscaling_notification_topic == null ? 1 : 0

  name = "${local.cluster_name}-autoscaling-notifications"

  tags = var.tags
}

resource "aws_sns_topic_subscription" "autoscaling_notifications" {
  count = local.autoscaling_enabled && var.autoscaling_notification_topic == null ? 1 : 0

  topic_arn = aws_sns_topic.autoscaling_notifications[0].arn
  protocol  = "email"
  endpoint  = "admin@example.com" # Change this to your email
}

# ========================================
# Auto Scaling Group Notifications
# ========================================

# Compute Node Group Notifications
resource "aws_autoscaling_notification" "compute_notifications" {
  for_each = local.autoscaling_enabled && var.compute_autoscaling_enabled && var.enable_autoscaling_alerts ? var.node_pools : {}

  group_names = [aws_autoscaling_group.node[each.key].name]

  notifications = [
    "autoscaling:EC2_INSTANCE_LAUNCH",
    "autoscaling:EC2_INSTANCE_TERMINATE",
    "autoscaling:EC2_INSTANCE_LAUNCH_ERROR",
    "autoscaling:EC2_INSTANCE_TERMINATE_ERROR",
  ]

  topic_arn = var.autoscaling_notification_topic != null ? var.autoscaling_notification_topic : aws_sns_topic.autoscaling_notifications[0].arn
}

# GPU Node Group Notifications
resource "aws_autoscaling_notification" "gpu_notifications" {
  count = local.autoscaling_enabled && var.enable_gpu_nodes && var.gpu_autoscaling_enabled && var.enable_autoscaling_alerts ? 1 : 0

  group_names = [aws_autoscaling_group.gpu_node[0].name]

  notifications = [
    "autoscaling:EC2_INSTANCE_LAUNCH",
    "autoscaling:EC2_INSTANCE_TERMINATE",
    "autoscaling:EC2_INSTANCE_LAUNCH_ERROR",
    "autoscaling:EC2_INSTANCE_TERMINATE_ERROR",
  ]

  topic_arn = var.autoscaling_notification_topic != null ? var.autoscaling_notification_topic : aws_sns_topic.autoscaling_notifications[0].arn
}

# ========================================
# Predictive Scaling (Optional)
# ========================================

resource "aws_autoscaling_policy" "compute_predictive" {
  for_each = local.autoscaling_enabled && var.compute_autoscaling_enabled && var.enable_predictive_scaling ? var.node_pools : {}

  name                   = "${local.cluster_name}-${each.key}-predictive"
  autoscaling_group_name = aws_autoscaling_group.node[each.key].name
  policy_type            = "PredictiveScaling"

  predictive_scaling_configuration {
    metric_specification {
      target_value = 70.0
      predefined_scaling_metric_specification {
        predefined_metric_type = "ASGAverageCPUUtilization"
        resource_label         = "testLabel"
      }
    }
    mode                         = "ForecastAndScale"
    scheduling_buffer_time       = 10
    max_capacity_breach_behavior = "IncreaseMaxCapacity"
    max_capacity_buffer          = 10
  }
}

# ========================================
# Spot Instance Configuration (Optional)
# ========================================

# Mixed Instances Policy for Spot Instances
resource "aws_autoscaling_group" "compute_spot" {
  for_each = local.autoscaling_enabled && var.compute_autoscaling_enabled && var.enable_spot_instances ? var.node_pools : {}

  name                = "${local.cluster_name}-${each.key}-spot"
  desired_capacity    = each.value.desired_capacity
  max_size            = each.value.max_capacity
  min_size            = each.value.min_capacity
  target_group_arns   = []
  vpc_zone_identifier = local.subnet_ids
  force_delete        = true

  mixed_instances_policy {
    instances_distribution {
      on_demand_base_capacity                  = 0
      on_demand_percentage_above_base_capacity = 100 - var.spot_instance_percentage
      spot_allocation_strategy                 = "capacity-optimized"
    }

    launch_template {
      launch_template_specification {
        launch_template_id = aws_launch_template.node[each.key].id
        version            = "$Latest"
      }
    }
  }

  tag {
    key                 = "Name"
    value               = "${local.cluster_name}-${each.key}-spot"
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

  # Add custom labels as tags
  dynamic "tag" {
    for_each = each.value.labels
    content {
      key                 = tag.key
      value               = tag.value
      propagate_at_launch = true
    }
  }

  depends_on = [aws_eks_cluster.main]

  lifecycle {
    create_before_destroy = true
  }
}
