# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

locals {
  enable_app_signals_effective = var.enable_app_signals && lookup(var.app_signals_supported_regions, var.region, false)
}

resource "aws_iam_role" "cloudwatch_addon" {
  count = var.enable_cloudwatch_observability ? 1 : 0
  name  = "${var.cluster_name}-cloudwatch-addon-irsa"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Principal = {
          Federated = var.oidc_provider_arn
        }
        Action = "sts:AssumeRoleWithWebIdentity"
        Condition = {
          StringEquals = {
            "${replace(var.oidc_provider_url, "https://", "")}:aud" = "sts.amazonaws.com"
            "${replace(var.oidc_provider_url, "https://", "")}:sub" = [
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
  count      = var.enable_cloudwatch_observability ? 1 : 0
  role       = aws_iam_role.cloudwatch_addon[0].name
  policy_arn = "arn:aws:iam::aws:policy/CloudWatchAgentServerPolicy"
}

resource "aws_iam_role_policy_attachment" "cloudwatch_addon_logs_policy" {
  count      = var.enable_cloudwatch_observability ? 1 : 0
  role       = aws_iam_role.cloudwatch_addon[0].name
  policy_arn = "arn:aws:iam::aws:policy/CloudWatchLogsFullAccess"
}

resource "aws_eks_addon" "cloudwatch_observability" {
  count                        = var.enable_cloudwatch_observability ? 1 : 0
  cluster_name                 = var.cluster_name
  addon_name                   = "amazon-cloudwatch-observability"
  addon_version                = var.cloudwatch_addon_version
  resolve_conflicts_on_create  = "OVERWRITE"
  resolve_conflicts_on_update  = "OVERWRITE"
  service_account_role_arn     = aws_iam_role.cloudwatch_addon[0].arn

  configuration_values = jsonencode(merge(
    var.enable_container_insights ? {
      agent = {
        config = {
          logs = {
            metrics_collected = {
              kubernetes = {
                enhanced_container_insights = true
                cluster_name                = var.cluster_name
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
}

resource "time_sleep" "wait_for_cloudwatch_addon" {
  count           = var.enable_cloudwatch_observability ? 1 : 0
  create_duration = "30s"

  depends_on = [aws_eks_addon.cloudwatch_observability]
}

resource "aws_cloudwatch_log_group" "container_insights_application" {
  count             = var.enable_cloudwatch_observability ? 1 : 0
  name              = "/aws/containerinsights/${var.cluster_name}/application"
  retention_in_days = var.cloudwatch_log_retention_days

  tags = merge(var.tags, {
    Name = "${var.cluster_name}-container-insights-application"
  })
}

resource "aws_cloudwatch_log_group" "container_insights_dataplane" {
  count             = var.enable_cloudwatch_observability ? 1 : 0
  name              = "/aws/containerinsights/${var.cluster_name}/dataplane"
  retention_in_days = var.cloudwatch_log_retention_days

  tags = merge(var.tags, {
    Name = "${var.cluster_name}-container-insights-dataplane"
  })
}

resource "aws_cloudwatch_log_group" "container_insights_host" {
  count             = var.enable_cloudwatch_observability ? 1 : 0
  name              = "/aws/containerinsights/${var.cluster_name}/host"
  retention_in_days = var.cloudwatch_log_retention_days

  tags = merge(var.tags, {
    Name = "${var.cluster_name}-container-insights-host"
  })
}

resource "aws_cloudwatch_log_group" "container_insights_performance" {
  count             = var.enable_cloudwatch_observability ? 1 : 0
  name              = "/aws/containerinsights/${var.cluster_name}/performance"
  retention_in_days = var.cloudwatch_log_retention_days

  tags = merge(var.tags, {
    Name = "${var.cluster_name}-container-insights-performance"
  })
}

