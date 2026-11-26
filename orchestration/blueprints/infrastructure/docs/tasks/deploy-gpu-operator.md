# Deploy GPU Operator

## Overview

Installs the NVIDIA GPU Operator into an existing Kubernetes cluster using Helm. The task:

- Adds the configured Helm repository (with NGC authentication)
- Creates the target namespace (idempotent)
- Creates a docker-registry pull secret from your NGC API key (optional)
- Pulls and untars the chart into a working directory
- Writes a `values.yaml` composed from task and user overrides
- Installs the release with `--wait` and logs diagnostics if something fails
- Waits for all pods in the namespace to be Running or Succeeded
- When MIG is enabled, waits for MIG allocatable resources and reports the applied profile, graphics support, and Kubernetes resource names to request in workloads

This task is invoked automatically by `setup-infra` for `generic-k8s` and `microk8s` environments, but it can also be used directly in workflows.

## Parameters

| Parameter | Type | Default | Required | Description |
|----------|------|---------|----------|-------------|
| `name` | string | `gpu-operator` | No | Helm release name |
| `namespace` | string | `gpu-operator` | No | Target namespace |
| `chart` | string | `nvidia/gpu-operator` | No | Full Helm chart reference |
| `repo` | string | `https://helm.ngc.nvidia.com/nvidia` | No | Helm repo URL |
| `version` | string | `""` | No | Chart version; leave empty to use repo default |
| `work_dir` | string | `gpu-operator-workspace` | No | Work directory for pulled chart and values |
| `values` | map | `{}` | No | Additional Helm values; merged last to win |
| `registry_secret.enabled` | bool | `true` | No | Create a docker-registry secret for nvcr.io |
| `registry_secret.name` | string | `nvcr-creds` | No | Secret name |
| `registry_secret.server` | string | `nvcr.io` | No | Docker registry server |
| `registry_secret.username` | string | `'$oauthtoken'` | No | Username for registry authentication |
| `skip` | bool | `false` | No | If true, skip this task |
| `mig` | object | (optional) | No | **EKS or AKS** when `deploy-k8s` defines MIG node pools (`eks.node_group` / `aks.node_group` with `mig_enabled: true`). Enables the MIG + GPU operator flow. On **EKS**, mig-manager ConfigMap partitioning is used; on **AKS**, MIG partitions come from the node pool `gpu_instance` setting — GPU Operator keeps mig-manager **disabled** but still applies ClusterPolicy `mig.strategy`, per-pool device-plugin ConfigMaps, driver, and post-install node labels. See [MIG on EKS](deploy-k8s.md#mig-on-eks-node-pools) and [AKS configuration](deploy-k8s.md#aks-configuration) in deploy-k8s. |
| `mig.enabled` | bool | `false` | No | When `true` and deploy-k8s reports MIG pools (`DeployK8s.EKS` or `DeployK8s.AKS`), render the Helm `mig` / `devicePlugin` values (and on EKS, mig-manager ConfigMap); apply `nvidia.com/mig.config` / `nvidia.com/device-plugin.config` labels after install. |
| `mig.driver_version` | string | `580.126.09` (if unset) | No | NVIDIA driver version passed to the operator driver chart. |
| `mig.cluster_mig_strategy` | string | `auto` | No | `auto`, `single`, or `mixed` — maps to Helm/ClusterPolicy `mig.strategy`. The GPU operator applies a **single** strategy cluster-wide. If any node pool is `type: mixed`, you typically need `auto` or `mixed`; if you force `single` while a `mixed` pool exists, the task will fail. When the cluster is `mixed`, GFD may label all MIG nodes with `nvidia.com/mig.strategy: mixed` and pods should request the allocatable `nvidia.com/mig-*` resources (see `kubectl describe node`), not `nvidia.com/gpu`. |
| `mig.<node_pool_name>` | object | - | If `mig.enabled` | One block per MIG node pool from [`deploy-k8s.eks.node_group`](deploy-k8s.md#mig-on-eks-node-pools) or [`deploy-k8s.aks.node_group`](deploy-k8s.md#aks-configuration). The key must match the node group key (e.g. `migpool`, `mixed-mig`). |
| `mig.<node_pool_name>.type` | string | - | Yes* | `single` (one MIG profile for the whole GPU) or `mixed` (several profile sizes on one GPU). |
| `mig.<node_pool_name>.profiles` | list of strings | - | Yes* | MIG instance profiles or standard geometries, e.g. `2g.48gb+gfx` (match your GPU and driver). *Required when the pool block is present. |

## Requirements

- `ngc.api_key` must be configured for accessing NGC Helm and nvcr.io
- `k8s.kubeconfig` (for generic clusters) or MicroK8s access via `setup-infra`

## Examples

### Install with explicit version

```yaml
tasks:
  deploy-gpu-operator:
    version: v25.3.1
```

### Override values

```yaml
tasks:
  deploy-gpu-operator:
    values:
      driver:
        enabled: true
      toolkit:
        enabled: true
      devicePlugin:
        enabled: true
```

### Skip in a workflow

```yaml
tasks:
  deploy-gpu-operator:
    skip: true
```

### MIG on EKS or AKS (per-pool `mixed` and `single` pools)

Use the same `mig` structure for **EKS** or **AKS**: pool keys under `mig` must match `deploy-k8s.eks.node_group` or `deploy-k8s.aks.node_group` entries with `mig_enabled: true`. The following matches the `workspaces/eks-mig/dante.yaml` example: one **mixed** pool (2× small slice + 1× larger slice) and one **single** pool (one profile repeated per GPU). On AKS, use your pool name (often `migpool`) as the YAML key instead of `mixed-mig` / `single-mig` if that is how you named the pool in deploy-k8s.

```yaml
tasks:
  deploy-gpu-operator:
    version: "25.3.4"
    mig:
      enabled: true
      driver_version: "580.126.20"
      # cluster_mig_strategy: auto  # default: use mixed if any pool is type: mixed; see Parameters above
      mixed-mig:
        type: mixed
        profiles:
          - "2g.48gb+gfx"
          - "1g.24gb+gfx"
          - "1g.24gb+gfx"
      single-mig:
        type: single
        profiles:
          - "2g.48gb+gfx"
```

Pool keys (`mixed-mig`, `single-mig`) must be identical to the MIG `node_group` names under `tasks.deploy-k8s.eks.node_group`. Profile strings must be valid for your hardware (this sample targets RTX Pro 6000 / Blackwell-class `g7e.4xlarge`-style MIG; adjust for your SKU).

### Reading the MIG inventory

After the GPU Operator installs and Dante applies the `nvidia.com/mig.config` labels, the task inspects the MIG nodes. On EKS it waits for `nvidia.com/mig-*` allocatable resources when a mixed pool is configured, finds the `nvidia-mig-manager` pod for each MIG node, and runs `nvidia-smi -L` from that pod when possible.

The log output includes:

- the Kubernetes node name
- the applied profile label, such as `all-1g.24gb-gfxx2-2g.48gb-gfxx1`
- the cluster MIG strategy, such as `mixed`
- whether the profile string or `nvidia-smi` output indicates graphics support (`+gfx`)
- the allocatable resource names and quantities, such as `nvidia.com/mig-1g.24gb=2,nvidia.com/mig-2g.48gb=1`
- a scheduling hint showing the resource name a pod should request

You can confirm the same information with Kubernetes:

```bash
kubectl get nodes -l workload-type=mig -o json | jq -r '
.items[]
| {
    node: .metadata.name,
    migConfig: .metadata.labels["nvidia.com/mig.config"],
    migStrategy: .metadata.labels["nvidia.com/mig.strategy"],
    allocatable: (.status.allocatable | with_entries(select(.key | startswith("nvidia.com/"))))
  }'
```

For mixed MIG strategy, use the allocatable resource names exactly as Kubernetes reports them. A configured profile can include `+gfx`, but the Kubernetes resource name does not include `+gfx`. For example, a `2g.48gb+gfx` profile is requested as:

```yaml
nvidia.com/mig-2g.48gb: "1"
```

not:

```yaml
nvidia.com/gpu.Mig.2g.48gb+gfx: "1"
```

### Scheduling different Kit workloads on different slices

The following example uses one mixed EKS MIG pool with one `2g.48gb+gfx` slice and two `1g.24gb+gfx` slices. The Kit task requests one `1g.24gb` resource. The image fields are omitted here; configure them as needed for your environment.

```yaml
tasks:
  deploy-gpu-operator:
    version: "25.3.4"
    mig:
      enabled: true
      driver_version: "580.126.20"
      mixed-mig:
        type: mixed
        profiles:
          - "2g.48gb+gfx"
          - "1g.24gb+gfx"
          - "1g.24gb+gfx"

  deploy-slim-kit-task:
    gpu_resource_name: "nvidia.com/mig-1g.24gb"
    gpu_resource_quantity: "1"
    kit_memory: "24Gi"
    node_selector:
      workload-type: mig
      node-group: mixed-mig
```

After both workloads are running, this command shows which MIG resource each Kit pod requested:

```bash
kubectl get pods -n omni-streaming -o json | jq -r '
["Name", "Request"],
(
  .items[]
  | select(.metadata.name | test("^(kit-0|kit-app-)"))
  | . as $pod
  | $pod.spec.containers[]
  | select((.resources.requests // {}) | keys[]? | startswith("nvidia.com/"))
  | [
      $pod.metadata.name,
      ((.resources.requests // {}) | to_entries[] | select(.key | startswith("nvidia.com/")) | "\(.key)=\(.value)")
    ]
)
| @tsv' | column -t
```

## Usage with setup-infra

`setup-infra` invokes this task for `generic-k8s` and `microk8s` to ensure GPUs are ready before application installs. You can still override parameters in `tasks.deploy-gpu-operator` and they will be used when `setup-infra` delegates to this task.

