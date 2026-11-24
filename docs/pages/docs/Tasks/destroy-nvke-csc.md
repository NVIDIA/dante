<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# destroy-nvke-csc

## Overview

Removes the common-services cluster that
[`provision-nvke-csc`](provision-nvke-csc.md) created. The task acts only on
the record that `provision-nvke-csc` keeps on the target in
`<dir>/<cluster_name>.dante-state.json`. It never finds resources by process
name or path.

The task runs one step on the workflow's SSH target. In order:

1. **Guest**, when the record says the task started a bootstrap:

    - Stop `dante-nvke-bootstrap.service` and check that it is inactive.
    - Delete the seed kind cluster (`nvkectl-bootstrap`, nerdctl provider)
      and check that it is gone.
    - With `reset_node`, run `kubeadm reset -f` when the node has
      control-plane manifests, and check that none remain.
    - Remove `guest_dir` (the clients, the site spec, the SPIRE CA and the
      bootstrap state), so the next provision starts over.

2. **Target**: remove the kubeconfig, the cluster CA and the etcd encryption
   key from `dir`, and check that each is gone.
3. **Host routes**: remove each route the record lists while it is still
   exactly the route that `provision-nvke-csc` added. A route that changed
   since then belongs to someone else and stays.
4. **Record**: remove the record.

The task keeps the guest's data volume, its container images, the kubelet
pod-limit drop-in, the SPIRE agent configuration and the tool cache in `dir`.
A later `provision-nvke-csc` uses them again.

When any step fails, the task stops with an error and keeps the record and
everything not yet removed. Run it again to retry. Without a record, the task
changes nothing and reports `state: absent`. A second run is therefore a
no-op.

When the dsx-site host container is not running (`destroy-dsx-site` ran
first), the guest went with the site. The task then cleans the target only.
Run `destroy-nvke-csc` before `destroy-dsx-site` when you keep the site.

## Requirements

- The workspace SSH connection. The SSH user needs passwordless `sudo`, and
  Docker when `host_container` is set.
- `python3` on the target.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip the task. |
| `host_container` | string | `dsx-site-host` | No | dsx-site host container that runs the site's `vm` CLI. Empty when the site runs on the host itself. |
| `operator` | string | `ubuntu` | No | Site operator who owns the VM daemon. |
| `guest` | string | `csc-host` | No | VM that is the cluster's node. |
| `guest_dir` | string | `/opt/dante-nvke` | No | `provision-nvke-csc`'s `guest_dir`. |
| `dir` | string | `/var/lib/dante/nvke` | No | `provision-nvke-csc`'s `dir`. The record is read from here. |
| `cluster_name` | string | `dsx-sim-csc` | No | Cluster to remove. |
| `confirm_cluster` | string | — | Yes | Must equal `cluster_name`. |
| `reset_node` | boolean | `true` | No | Run `kubeadm reset -f` in the guest. `false` skips only the reset; the rest of the teardown runs. |

Use the same `host_container`, `operator`, `guest`, `guest_dir`, `dir` and
`cluster_name` as `provision-nvke-csc`, for example with a YAML anchor.

## Results

| Field | Description |
| --- | --- |
| `cluster_name` | The cluster's name. |
| `state` | `removed`, or `absent` when the target holds no record. |
| `guest_reachable` | Whether the task cleaned the guest. `false` when the site was gone. |
| `node_reset` | Whether `kubeadm reset -f` ran. |
| `removed_files` | Files removed from `dir`. |
| `removed_routes` | Host routes removed. |
| `validation` | `destroyed`, or `dry-run`. |

## Example

```yaml
tasks:
  provision-nvke-csc: &csc
    cluster_name: dsx-sim-csc
    host_routes: [10.44.0.0/15]
  destroy-nvke-csc:
    cluster_name: dsx-sim-csc
    confirm_cluster: dsx-sim-csc

workflows:
  csc-teardown:
    - destroy-nvke-csc
    - destroy-dsx-site
```

## Dry run

In dry-run, the task validates its settings and lists the files it would
remove from `dir`, including the record. It does not connect to the host.

A wrong `confirm_cluster` and other unusable settings fail when the workflow
starts, before any task runs.
