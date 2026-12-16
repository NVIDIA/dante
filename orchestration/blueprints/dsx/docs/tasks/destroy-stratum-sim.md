<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Destroy StratumSIM Task

## Overview

`destroy-stratum-sim` removes the named StratumSIM Deployment, its runtime and
inventory ConfigMaps, and its API and device management Services. The namespace
and unrelated resources are retained. Dataset source files are unchanged.

For persistent instances, warm and full destroy delete the SQLite claim, wait for Kubernetes to reclaim its backing volume, and remove the startup inventory Secret. A retained volume or provisioner failure prevents successful cleanup. Repeat the task after correcting the storage issue.

The task first checks ownership of the complete resource set, including a
consistent dataset and rack-selection identity. It refuses to delete foreign
or mismatched resources before beginning cleanup. Repeated cleanup succeeds
when the owned resources have already been removed. This task is usable without
a previous deploy-task result.

Stop or detach callers that use the simulator before cleanup. This task does
not remove NICo inventory, change NICo's RMS configuration, or stop an RMS
deployment. Removing Services releases their ClusterIPs; a later new deployment
can receive different IPs and requires consumers to use the new inventory.

For full MicroK8s lab cleanup, `skip_if_microk8s_absent: true` permits a no-op
when a bounded SSH probe proves both `/snap/microk8s` and `/var/snap/microk8s`
absent. Existing ancestors must be traversable; leftover installation/data
entries and dangling symlinks prevent this shortcut. Transport or permission
failures are errors, and an unavailable Kubernetes API is not proof of absence.
Use the option only for the workflow's known MicroK8s snap cluster. Confirmation
remains required; dry-run plans normal cleanup without remote probes.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip cleanup |
| `skip_if_microk8s_absent` | boolean | `false` | No | MicroK8s lab only: skip Kubernetes cleanup after proving the snap installation and data directories are absent |
| `confirm` | boolean | `false` | Yes | Set true to acknowledge removal of the named simulator and management Services |
| `namespace` | string | `stratumsim` | No | Namespace containing the instance; retained |
| `name` | string | `stratumsim` | No | Exact instance identity used by `deploy-stratum-sim` |

SSH and kubeconfig settings come from the workflow's `ssh` and `k8s`
configuration. Cleanup has a bounded five-minute timeout.

## Example

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

ssh:
  ip_address: YOUR_NICO_HOST
  user: YOUR_REMOTE_USER
  ssh_key_path: /absolute/local/path/to/ssh-key
k8s:
  kubeconfig_path: /absolute/remote/path/to/kubeconfig

tasks:
  destroy-stratum-sim:
    namespace: stratumsim
    name: stratumsim
    confirm: true

workflows:
  destroy:
    - destroy-stratum-sim
```

When running Dante in Docker, publish the configured Visualizer port, for
example `-p 127.0.0.1:8888:8888`. In a dry-run validation copy, set
`global.exec_mode: dry-run` and `tofu.iac_directory` to the repository's `iac`
directory. Dry-run still requires `confirm: true`, records the intended scope,
and makes no cluster reads or deletions.

## Results

| Field | Description |
|---|---|
| `removed` | Resource kind/name pairs actually removed; empty for an already-absent instance or dry-run |
| `planned` | True when cleanup was planned in dry-run |
| `skip_reason` | `microk8s-absent` when the explicit host probe allowed early cleanup to continue; otherwise omitted |
