# AKS Cluster with Multiple Node Pools

This Terraform configuration creates an Azure Kubernetes Service (AKS) cluster with:

1. **Agent Pool (default)** — system pool on the cluster (`agentpool`)
2. **User node pools** — defined by the `node_pools` map (defaults: `gpupool`, `cachepool`; optional MIG pools such as `migpool`)

Dante’s `deploy-k8s` task passes `node_pools` from `tasks.deploy-k8s.aks.node_group` (with defaults when omitted). Each pool supports VM size, scaling, `node_labels`, `node_taints`, and optional MIG (`mig_enabled`, `mig_gpu_instance_profile`, `gpu_instance` / `gpu_driver` in Azure).

## Prerequisites

- Azure CLI installed and configured
- Terraform or OpenTofu (1.0+)
- Azure subscription with required permissions

## Setup Instructions

1. Initialize Terraform / OpenTofu:

   ```bash
   terraform init
   ```

2. Provide credentials (subscription, tenant, client id/secret) and `terraform.tfvars` as needed.

3. Review the plan:

   ```bash
   terraform plan
   ```

4. Apply:

   ```bash
   terraform apply
   ```

## Configuration

### Required variables

- `resource_group_name`
- `cluster_name`
- `subscription_id`, `tenant_id`, `client_id`, `client_secret`

### Main optional variables

- `location` (default: `eastus`)
- `kubernetes_version`
- `node_pools` — map of named pools; see `variables.tf` default for `gpupool` and `cachepool`

### State migration

If upgrading from a version that used separate `azurerm_kubernetes_cluster_node_pool.gpupool` / `cachepool` resources, `moved.tf` handles state moves. If you previously used `migpool` with `count`, run the `terraform state mv` command documented in `moved.tf`.

## Cleanup

```bash
terraform destroy
```

## Notes

- Pool names must be ≤12 characters, lowercase alphanumeric.
- The GPU pool default uses autoscaling when `min_count != max_count`.
- MIG pools set `gpu_instance` and `gpu_driver = "None"` so the GPU operator can manage drivers.
