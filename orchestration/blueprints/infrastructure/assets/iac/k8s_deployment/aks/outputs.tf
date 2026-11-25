# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

output "resource_group_name" {
  value = azurerm_resource_group.aks_rg.name
}

output "id" {
  value = azurerm_kubernetes_cluster.aks.id
}


output "kubernetes_cluster_name" {
  value = azurerm_kubernetes_cluster.aks.name
}

output "client_certificate" {
  value     = azurerm_kubernetes_cluster.aks.kube_config[0].client_certificate
  sensitive = true
}

output "client_key" {
  value     = azurerm_kubernetes_cluster.aks.kube_config[0].client_key
  sensitive = true
}

output "cluster_ca_certificate" {
  value     = azurerm_kubernetes_cluster.aks.kube_config[0].cluster_ca_certificate
  sensitive = true
}

output "cluster_password" {
  value     = azurerm_kubernetes_cluster.aks.kube_config[0].password
  sensitive = true
}

output "cluster_username" {
  value     = azurerm_kubernetes_cluster.aks.kube_config[0].username
  sensitive = true
}

output "host" {
  value     = azurerm_kubernetes_cluster.aks.kube_config[0].host
  sensitive = true
}

output "kube_config" {
  value     = azurerm_kubernetes_cluster.aks.kube_config_raw
  sensitive = true
}

output "external_dns_client_id" {
  value = azurerm_user_assigned_identity.external_dns_identity.client_id
}

output "log_analytics_workspace_id" {
  value = azurerm_log_analytics_workspace.aks_logs.id
}

output "log_analytics_workspace_name" {
  value = azurerm_log_analytics_workspace.aks_logs.name
}

output "log_analytics_workspace_resource_id" {
  value = azurerm_log_analytics_workspace.aks_logs.id
}
