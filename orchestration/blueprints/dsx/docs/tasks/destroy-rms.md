<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# destroy-rms

## Overview

Removes a DANTE-owned RMS Helm release, waits for Kubernetes removal, and deletes
the task's ownership ConfigMap. A missing release is a successful no-op when
no DANTE-owned cleanup remains.
Namespaces, external databases, persistent volume claims, host firmware storage,
and independently created Secrets are retained. `data_retained` describes these
persistent resources; in-memory RMS state and job tracking are lost.

The task always runs Helm uninstall with `--no-hooks`. This suppresses the
upstream chart's database-drop hook, including when an older owned release has
that hook enabled. It does not delete a shared namespace or adopt unrelated
Helm resources.

Uninstall uses `--cascade foreground --wait` so Helm waits for Kubernetes to
remove the RMS Deployment and its dependent Pods. Before clearing its
ownership marker, the task also verifies that no RMS Pods remain running,
pending, or terminating. This check applies to retries after a timed-out
uninstall has already removed the Helm release record. Remaining nonterminal
Pods, unreadable Pod state, or an invalid Pod list fail the task and retain the
marker for retry; the task does not delete orphaned Pods itself.

Full MicroK8s lab workflows can set `skip_if_microk8s_absent: true` to continue
host cleanup when installation failed before a cluster existed. A bounded SSH
probe must find both `/snap/microk8s` and `/var/snap/microk8s` absent, with
traversable existing ancestors. Any installation/data entry, including a
dangling symlink, prevents the shortcut. Transport and permission errors fail
the task; an unreachable Kubernetes API does not establish absence. Use this
option only for the workflow's known MicroK8s snap cluster. Dry-run records
normal cluster cleanup without probing the host.

## Caller shutdown

`destroy-rms` is a standalone task. A full lab teardown uses the two phases of
[destroy-nico](destroy-nico.md#teardown-with-rms) to remove callers while keeping
the cluster and simulator available for RMS shutdown:

1. Run `destroy-nico` with `phase: applications` and `best_effort: false`.
   This deregisters machines while Core is available, then removes the NICo
   applications, including `nico-api`.
2. Run `destroy-rms` with `clients_detached: false`, retaining its caller check.
3. Run `destroy-stratum-sim`.
4. Run `destroy-nico` with `phase: infrastructure` to remove prerequisites,
   lab artifacts, and the cluster.

Give every step `run_when: healthy` so a failed caller shutdown or RMS uninstall
stops the teardown before dependent resources are removed. Stop any other RMS
callers and finish known jobs before starting this workflow.

For RMS-only removal while NICo stays in place, first detach its callers and
finish known jobs, then set `clients_detached: true`. Without that
acknowledgement the task rejects a `nico-api` Deployment with active replicas
or any nonterminal NICo API Pod in `nico_namespace`, including terminating or
orphaned Pods. Completed migration Job Pods do not block cleanup. This checks
that known caller; other clients must also be stopped explicitly. The task does not edit NICo's
configuration or use an RMS drain/cancel API. Such a public API is not available
in the reviewed RMS server.

RMS handles SIGTERM and cooperatively cancels in-flight jobs; this does not
guarantee that operations already started on hardware stop. Releases installed
with `deploy-rms` have 330 seconds of termination grace from initial creation.
Leave enough task timeout for shutdown. NICo rack features remain unavailable
after RMS is removed until their service is restored.

## Parameters

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | Skip removal. |
| `skip_if_microk8s_absent` | boolean | `false` | MicroK8s lab only: skip Kubernetes cleanup after proving its remote snap installation and data directories are absent. |
| `namespace` | string | `rms` | Namespace containing the DANTE-owned release. |
| `release` | string | `rms` | DANTE-owned Helm release name. |
| `nico_namespace` | string | `nico-system` | Namespace checked for active `nico-api` Deployment replicas and nonterminal API Pods. |
| `clients_detached` | boolean | `false` | Explicit acknowledgement that all callers were already detached; allows NICo to remain running. |
| `wait_timeout_seconds` | integer | `600` | Overall removal deadline, 1–3600 seconds. |

## Example

Add these tasks to an already configured workspace. Its SSH connection,
kubeconfig, `global.block_on_exit: always`, and enabled Visualizer remain in effect.

```yaml
tasks:
  destroy-rms:
    namespace: rack-manager
    release: rack-manager
    # Keep the caller check enabled; the applications phase removes NICo.
    clients_detached: false
    wait_timeout_seconds: 600
    run_when: healthy
  destroy-nico:
    best_effort: false
    run_when: healthy
  destroy-stratum-sim:
    namespace: stratumsim
    name: stratumsim
    confirm: true
    run_when: healthy

workflows:
  destroy-nico-with-rms:
    - name: destroy-nico
      config:
        phase: applications
    - destroy-rms
    - destroy-stratum-sim
    - name: destroy-nico
      config:
        phase: infrastructure
```

Merge the `destroy-nico` block from the full NICo workspace. When a test Job
is present, run `destroy-rms-tests` before removing the RMS release. Source
checkouts and registry images produced by `deploy-rms` are retained.

Dry-run records the intended uninstall without connecting to the cluster or
claiming that live callers, ownership, or shutdown were verified.

## Results

| Field | Meaning |
| --- | --- |
| `executed` | Whether cleanup ran. |
| `namespace`, `release` | Requested release identity. |
| `removed` | Whether an existing release was uninstalled. |
| `data_retained` | Persistent resources were not explicitly purged; memory state is not retained. |
| `skip_reason` | `microk8s-absent` when the explicit host probe allowed early cleanup to continue; otherwise omitted. |
