<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# destroy-nico-rms

## Overview

Removes a DANTE-owned RMS Helm release, waits for Kubernetes removal, and deletes
the task's ownership ConfigMap. Missing releases are a successful no-op.
Namespaces, external databases, persistent volume claims, host firmware storage,
and independently created Secrets are retained. `data_retained` describes these
persistent resources; in-memory RMS state and job tracking are lost.

The task always runs Helm uninstall with `--no-hooks`. This suppresses the
upstream chart's database-drop hook, including when an older owned release has
that hook enabled. It does not delete a shared namespace or adopt unrelated
Helm resources.

Full MicroK8s lab workflows can set `skip_if_microk8s_absent: true` to continue
host cleanup when installation failed before a cluster existed. A bounded SSH
probe must find both `/snap/microk8s` and `/var/snap/microk8s` absent, with
traversable existing ancestors. Any installation/data entry, including a
dangling symlink, prevents the shortcut. Transport and permission errors fail
the task; an unreachable Kubernetes API does not establish absence. Use this
option only for the workflow's known MicroK8s snap cluster. Confirmation remains
required. Dry-run records normal cluster cleanup without probing the host.

## Caller shutdown

`destroy-nico-rms` is a standalone task, not a stage of
[destroy-nico](destroy-nico.md). Because `destroy-nico` removes the NICo
releases and the Kubernetes cluster in one task, a full lab teardown runs
`destroy-nico-rms` before it and retains the simulators and cluster until RMS is
gone:

1. Run `destroy-nico-rms` with `clients_detached: true`, because `nico-api` is
   still running at this point.
2. Run `destroy-stratum-sim`.
3. Run `destroy-nico`, which removes NICo, its prerequisites and the cluster.

Give these steps `run_when: healthy` so a failed RMS uninstall stops the
teardown before the cluster is reset.

For RMS-only removal while NICo stays in place, first detach its callers and
finish known jobs, then set `clients_detached: true`. Without that acknowledgement the task rejects a running
`nico-api` Deployment in `nico_namespace`. This is a check of that known caller,
not proof that every possible client is idle. The task does not edit NICo's
configuration or use an RMS drain/cancel API. Such a public API is not available
in the reviewed RMS server.

RMS handles SIGTERM and cooperatively cancels in-flight jobs; this does not
guarantee that operations already started on hardware stop. Releases installed
with `deploy-nico-rms` have at least 330 seconds of termination grace. Leave
enough task timeout for shutdown. NICo rack features remain unavailable after
RMS is removed until their service is restored.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip removal. |
| `skip_if_microk8s_absent` | boolean | `false` | MicroK8s lab only: skip Kubernetes cleanup after proving its remote snap installation and data directories are absent. |
| `confirm` | boolean | `false` | Must be `true` to acknowledge release removal. |
| `namespace` | string | `rack-manager` | Namespace containing the DANTE-owned release. |
| `release` | string | `rack-manager` | DANTE-owned Helm release name. |
| `nico_namespace` | string | `nico-system` | Namespace checked for the `nico-api` Deployment. |
| `clients_detached` | boolean | `false` | Explicit acknowledgement that all callers were already detached; allows NICo to remain running. |
| `wait_timeout_seconds` | integer | `600` | Overall removal deadline, 1–3600 seconds. |

## Example

Add these tasks to an already configured workspace. Its SSH connection,
kubeconfig, `global.block_on_exit: always`, and enabled Visualizer remain in effect.

```yaml
tasks:
  destroy-nico-rms:
    confirm: true
    namespace: rack-manager
    release: rack-manager
    # Callers were detached, or destroy-nico follows immediately.
    clients_detached: true
    wait_timeout_seconds: 600
    run_when: healthy
  destroy-stratum-sim:
    namespace: stratumsim
    name: stratumsim
    confirm: true
    run_when: healthy

workflows:
  destroy-nico-with-rms:
    - destroy-nico-rms
    - destroy-stratum-sim
    - destroy-nico
```

Merge the `destroy-nico` block from the full NICo workspace.

Dry-run records the intended uninstall without connecting to the cluster or
claiming that live callers, ownership, or shutdown were verified.

## Results

| Field | Meaning |
| --- | --- |
| `namespace`, `release` | Requested release identity. |
| `removed` | Whether an existing release was uninstalled. |
| `data_retained` | Persistent resources were not explicitly purged; memory state is not retained. |
| `skip_reason` | `microk8s-absent` when the explicit host probe allowed early cleanup to continue; otherwise omitted. |
