<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# install-vmaas-tenant-sdn

Installs Multus, FRR, OVN Kubernetes, reflector and the SR-IOV device plugin in the tenant cluster. Requires the mirrored tenant admin kubeconfig on the NICo admin cluster and registry pull credentials for the SDN images. Install before provisioning workers; DaemonSets start when matching workers join.

The device plugin advertises existing native mlx5 VFs (`15b3:101e`, driver `mlx5_core`) as `nvidia.com/asap2_vf`. It selects Linux workers labeled `nodeType=gpu`, requests vhost-net access, and disables RDMA device allocation. It does not create VFs, change driver bindings, or configure switchdev. Host VF creation must be made persistent separately. Workloads must request the advertised resource to receive a device.

## Parameters

| Parameter | Default | Description |
|---|---|---|
| `skip` | `false` | Skip the entire task. |
| `mirror_namespace` | `launchlayer-dh` | Namespace of the mirrored kubeconfig Secret. |
| `mirror_secret_name` | `tenant-admin-kubeconfig` | Mirrored kubeconfig Secret. |
| `pull_secret_name` | `ngc-launchlayer-vmaas-dev-registry-creds` | Pull Secret created in tenant SDN namespaces. |
| `ngc_launchlayer_api_key` | Empty | Registry credential; may be omitted when pull Secrets already exist. Supports `NGC_LAUNCHLAYER_API_KEY`. |
| `service_cidr` | `10.112.0.0/12` | Tenant Service CIDR. Must match the control plane. |
| `pod_network` | `172.16.0.0/16/26` | OVN pod CIDR and per-node subnet size. |
| `coredns_cluster_ip` | `10.112.0.10` | Tenant DNS Service IP. |
| `pod_mtu` | `1392` | Pod MTU for the lab overlay. |
| `image_repository_prefix` | `nvcr.io/fcypcg1knhby/vmaas-dev` | Repository prefix for SDN images. |
| `skip_sriov_device_plugin` | `false` | Skip plugin installation; does not uninstall an existing plugin. |
| `sriov_resource_config` | Empty | JSON containing a nonempty `resourceList`; empty uses the mlx5 VF selector described above. |
| `sriov_device_plugin_image` | Empty | Override plugin image; empty uses upstream GHCR v3.11.0 pinned by digest. Independent of `image_repository_prefix`. |
| `sriov_node_selector` | Empty | Node label map; empty selects Linux `nodeType=gpu` workers. |

## Example

Add these settings to an existing VMaaS workspace with its NICo client configured:

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
tasks:
  install-vmaas-tenant-sdn:
    skip_sriov_device_plugin: false
    sriov_node_selector:
      kubernetes.io/os: linux
      nodeType: gpu
```

Execute the task against that workspace:

```sh
dante execute --workspace /path/to/workspace install-vmaas-tenant-sdn
```

The plugin ConfigMap and DaemonSet are named `dante-sriov-device-plugin` in `kube-system`. Repeated execution reapplies them; changes to resource configuration roll the pods. Dry-run previews the apply operation without staging files or changing the cluster. Installation does not wait for workers or resource registration.

Verify registration from the admin host:

```sh
kubectl --kubeconfig ~/.dante/vmaas/tenant-admin.conf get nodes \
  -o 'custom-columns=NAME:.metadata.name,VFS:.status.allocatable.nvidia\.com/asap2_vf'
```

The task returns `done` and the tenant `api_server` endpoint.
