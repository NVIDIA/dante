# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

resource "azurerm_resource_group" "aks_rg" {
  name     = var.resource_group_name
  location = var.location
}

resource "azurerm_log_analytics_workspace" "aks_logs" {
  name                = "${var.cluster_name}-logs"
  location            = azurerm_resource_group.aks_rg.location
  resource_group_name = azurerm_resource_group.aks_rg.name
  sku                 = "PerGB2018"
  retention_in_days   = var.log_analytics_retention_days
  
  tags = var.tags
}

resource "azurerm_kubernetes_cluster" "aks" {
  name                      = var.cluster_name
  location                  = azurerm_resource_group.aks_rg.location
  resource_group_name       = azurerm_resource_group.aks_rg.name
  dns_prefix                = var.dns_prefix
  kubernetes_version        = var.kubernetes_version
  oidc_issuer_enabled       = true
  workload_identity_enabled = true

  default_node_pool {
    name                 = "agentpool"
    node_count           = var.agentpool_node_count
    vm_size              = var.agentpool_vm_size
    auto_scaling_enabled = false
    type                 = "VirtualMachineScaleSets"
  }

  identity {
    type = "SystemAssigned"
  }

  oms_agent {
    log_analytics_workspace_id = azurerm_log_analytics_workspace.aks_logs.id
  }

  tags = var.tags
}

resource "azurerm_monitor_diagnostic_setting" "aks_diagnostics" {
  name                       = "${var.cluster_name}-diagnostics"
  target_resource_id         = azurerm_kubernetes_cluster.aks.id
  log_analytics_workspace_id = azurerm_log_analytics_workspace.aks_logs.id

  enabled_log {
    category = "kube-apiserver"
  }

  enabled_log {
    category = "kube-audit"
  }

  enabled_log {
    category = "kube-audit-admin"
  }

  enabled_log {
    category = "cloud-controller-manager"
  }

  enabled_log {
    category = "cluster-autoscaler"
  }

  enabled_log {
    category = "kube-scheduler"
  }

  enabled_log {
    category = "kube-controller-manager"
  }

  enabled_metric {
    category = "AllMetrics"
  }

  depends_on = [azurerm_kubernetes_cluster.aks]
}

resource "azurerm_kubernetes_cluster_node_pool" "pool" {
  for_each = var.node_pools

  name                  = each.key
  depends_on            = [azurerm_kubernetes_cluster.aks]
  kubernetes_cluster_id = azurerm_kubernetes_cluster.aks.id
  vm_size               = each.value.vm_size
  node_count            = each.value.node_count
  auto_scaling_enabled  = each.value.auto_scaling_enabled
  min_count             = each.value.auto_scaling_enabled ? each.value.min_count : null
  max_count             = each.value.auto_scaling_enabled ? each.value.max_count : null

  node_labels = each.value.node_labels
  node_taints = length(each.value.node_taints) > 0 ? [for t in each.value.node_taints : "${t.key}=${t.value}:${t.effect}"] : null

  gpu_instance = each.value.mig_enabled ? (trimspace(each.value.mig_gpu_instance_profile) != "" ? each.value.mig_gpu_instance_profile : "MIG1g") : null
  gpu_driver   = each.value.mig_enabled ? "None" : null # Skip AKS automatic driver installation when MIG — GPU operator manages driver

  tags = var.tags
}

resource "azurerm_user_assigned_identity" "external_dns_identity" {
  name                = "msi-externaldns"
  resource_group_name = azurerm_resource_group.aks_rg.name
  location            = azurerm_resource_group.aks_rg.location
}

resource "azurerm_federated_identity_credential" "external_dns_federated_identity" {
  name                = "msi-externaldns"
  resource_group_name = azurerm_resource_group.aks_rg.name
  audience            = ["api://AzureADTokenExchange"]
  issuer              = azurerm_kubernetes_cluster.aks.oidc_issuer_url
  parent_id           = azurerm_user_assigned_identity.external_dns_identity.id
  subject             = "system:serviceaccount:kube-system:external-dns"
  depends_on = [
    azurerm_user_assigned_identity.external_dns_identity,
  ]
}

data "azurerm_role_definition" "role_definition" {
  role_definition_id = "acdd72a7-3385-48ef-bd42-f606fba81ae7"
}

resource "azurerm_role_assignment" "reader" {
  name               = uuid()
  scope              = azurerm_resource_group.aks_rg.id
  role_definition_id = data.azurerm_role_definition.role_definition.id
  principal_id       = azurerm_user_assigned_identity.external_dns_identity.principal_id
  principal_type     = "ServicePrincipal"
  lifecycle {
    ignore_changes = [
      role_definition_name,
    ]
  }
}
