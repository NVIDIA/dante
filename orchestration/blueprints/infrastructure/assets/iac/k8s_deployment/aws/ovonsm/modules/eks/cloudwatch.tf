# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# IRSA role for CloudWatch addon-managed service accounts
resource "aws_iam_role" "cloudwatch_addon" {
  count = var.enable_cloudwatch_observability && var.manage_cloudwatch_addon_in_module ? 1 : 0
  name  = "${local.cluster_name}-cloudwatch-addon-irsa"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Principal = {
          Federated = aws_iam_openid_connect_provider.cluster.arn
        }
        Action = "sts:AssumeRoleWithWebIdentity"
        Condition = {
          StringEquals = {
            "${replace(aws_iam_openid_connect_provider.cluster.url, "https://", "")}:aud" = "sts.amazonaws.com"
            "${replace(aws_iam_openid_connect_provider.cluster.url, "https://", "")}:sub" = [
              "system:serviceaccount:amazon-cloudwatch:cloudwatch-agent",
              "system:serviceaccount:amazon-cloudwatch:fluent-bit"
            ]
          }
        }
      }
    ]
  })

  tags = var.tags
}

resource "aws_iam_role_policy_attachment" "cloudwatch_addon_agent_policy" {
  count      = var.enable_cloudwatch_observability && var.manage_cloudwatch_addon_in_module ? 1 : 0
  role       = aws_iam_role.cloudwatch_addon[0].name
  policy_arn = "arn:aws:iam::aws:policy/CloudWatchAgentServerPolicy"
}

resource "aws_iam_role_policy_attachment" "cloudwatch_addon_logs_policy" {
  count      = var.enable_cloudwatch_observability && var.manage_cloudwatch_addon_in_module ? 1 : 0
  role       = aws_iam_role.cloudwatch_addon[0].name
  policy_arn = "arn:aws:iam::aws:policy/CloudWatchLogsFullAccess"
}

# Amazon CloudWatch Observability Addon with comprehensive configuration
locals {
  enable_app_signals_effective = var.enable_app_signals && lookup(var.app_signals_supported_regions, var.region, false)
}

# AWS provider v4 style (resolve_conflicts)
resource "aws_eks_addon" "cloudwatch_observability_v4" {
  count                    = var.enable_cloudwatch_observability && var.manage_cloudwatch_addon_in_module ? 1 : 0
  cluster_name             = aws_eks_cluster.main.name
  addon_name               = "amazon-cloudwatch-observability"
  addon_version            = var.cloudwatch_addon_version
  resolve_conflicts        = "OVERWRITE"
  service_account_role_arn = aws_iam_role.cloudwatch_addon[0].arn

  configuration_values = jsonencode(merge(
    var.enable_container_insights ? {
      agent = {
        config = {
          logs = {
            metrics_collected = {
              kubernetes = {
                enhanced_container_insights = true
                cluster_name                = local.cluster_name
                metrics_collection_interval = var.cloudwatch_metrics_collection_interval
              }
            }
          }
          metrics = {
            namespace = "ContainerInsights"
            metrics_collected = {
              cpu = {
                measurement                 = ["cpu_usage_idle", "cpu_usage_iowait", "cpu_usage_user", "cpu_usage_system"]
                metrics_collection_interval = var.cloudwatch_metrics_collection_interval
                totalcpu                    = false
              }
              disk = {
                measurement                 = ["used_percent"]
                metrics_collection_interval = var.cloudwatch_metrics_collection_interval
                resources                   = ["*"]
              }
              diskio = {
                measurement                 = ["io_time", "read_bytes", "write_bytes", "reads", "writes"]
                metrics_collection_interval = var.cloudwatch_metrics_collection_interval
                resources                   = ["*"]
              }
              mem = {
                measurement                 = ["mem_used_percent"]
                metrics_collection_interval = var.cloudwatch_metrics_collection_interval
              }
              netstat = {
                measurement                 = ["tcp_established", "tcp_time_wait"]
                metrics_collection_interval = var.cloudwatch_metrics_collection_interval
              }
              swap = {
                measurement                 = ["swap_used_percent"]
                metrics_collection_interval = var.cloudwatch_metrics_collection_interval
              }
            }
          }
        }
      }
    } : {},
    local.enable_app_signals_effective ? {
      manager = {
        applicationSignals = {
          autoMonitor = {
            monitorAllServices = true
            restartPods        = true
          }
        }
      }
    } : {}
  ))

  depends_on = [
    aws_eks_cluster.main
  ]
}

# Small wait to allow addon-created resources to be ready
resource "time_sleep" "wait_for_cloudwatch_addon" {
  count           = var.enable_cloudwatch_observability && var.manage_cloudwatch_addon_in_module ? 1 : 0
  create_duration = "30s"

  depends_on = [aws_eks_addon.cloudwatch_observability_v4]
}

# Data sources for service accounts created by the addon
data "kubernetes_service_account" "cloudwatch_agent" {
  count = var.enable_cloudwatch_observability && var.manage_cloudwatch_addon_in_module ? 1 : 0

  metadata {
    name      = "cloudwatch-agent"
    namespace = "amazon-cloudwatch"
  }

  depends_on = [
    aws_eks_addon.cloudwatch_observability_v4,
    time_sleep.wait_for_cloudwatch_addon
  ]
}

data "kubernetes_service_account" "fluentbit" {
  count = var.enable_cloudwatch_observability && var.manage_cloudwatch_addon_in_module ? 1 : 0

  metadata {
    name      = "fluent-bit"
    namespace = "amazon-cloudwatch"
  }

  depends_on = [
    aws_eks_addon.cloudwatch_observability_v4,
    time_sleep.wait_for_cloudwatch_addon
  ]
}
