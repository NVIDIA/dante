# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

output "kubernetes_cluster_id" {
  description = "The name/id of the Kubernetes cluster"
  value       = var.kubernetes_cluster_id
}

output "kubernetes_api_endpoint" {
  description = "Endpoint for the Kubernetes API server"
  value       = var.kubernetes_api_endpoint
}

output "kubernetes_ca_certificate" {
  description = "Base64 encoded certificate data required to communicate with the cluster"
  value       = var.kubernetes_ca_certificate
}

output "node_pools" {
  description = "Map of node pools created"
  value       = var.node_pools
} 
