# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# State migration for existing clusters: fixed node pool resources -> for_each map.
# If you have an old `migpool` count resource, run after upgrade:
#   terraform state mv 'azurerm_kubernetes_cluster_node_pool.migpool[0]' 'azurerm_kubernetes_cluster_node_pool.pool["migpool"]'

moved {
  from = azurerm_kubernetes_cluster_node_pool.gpupool
  to   = azurerm_kubernetes_cluster_node_pool.pool["gpupool"]
}

moved {
  from = azurerm_kubernetes_cluster_node_pool.cachepool
  to   = azurerm_kubernetes_cluster_node_pool.pool["cachepool"]
}
