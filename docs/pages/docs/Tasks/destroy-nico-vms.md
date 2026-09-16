<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Destroy NICo VMs Task

## Overview

For a DPF deployment, set `dpf.enabled: true`. Deregister its Machines while
NICo is available, then remove NICo services and DPF prerequisites before
destroying the VMs. DPF cleanup requires the `dpf-operator-system` namespace
to be gone so its API VIP no longer owns the OOB interface. Set
`cleanup_expected_machines: false` when REST has already been removed.
The task uses Kubernetes access recorded during DPF preparation, restores
owned attachment fields when their resources still exist, stops scoped
registry/Redfish services, and removes the modeled VM networks. It retains
MicroK8s, images, the prepared NICo checkout, the installed VM daemon, and DPF
build artifacts under `<working_directory>/dpf/cache`.
The task stages the current cleanup scripts and executes its embedded DPF
cleanup script through the existing SSH client, using the saved ownership records.
Retain `dpf/runtime` until cleanup finishes. Kubernetes restoration checks resource
identity and changed fields before applying patches and rejects conflicting edits.
After removing the DPF networks, cleanup removes the MicroK8s certificate reissue
lock and bootstrap-token authentication setting only when this runtime added them.
DPF mode requires `remove_vm_dir: false`; use `uninstall-nico-vm-prereqs`
afterward with `remove_vm_dir: true` to remove the workspace and its caches.
Repeating completed DPF
cleanup is a no-op. The remainder of this page describes the non-DPF path.

`destroy-nico-vms` removes the VM-backed managed hosts while preserving the
NICo control plane. Before VM teardown, it deletes only the Expected Machine
IDs recorded with `created: true` by `exercise-nico-machine-flow` in the same
workflow. Reused Expected Machines are never deleted. Before removing VM state,
it stops any DPU Packer and QEMU image-build process tree owned by the same
DANTE workspace. It then restores the ConfigMaps, Deployments, replicas,
strategies, pod templates, Site Explorer Vault credentials, and optional
network resources captured before deployment; withdraws all `M+2` host network
exports; and runs
`vm stack down --force --remove-orphans` so resources owned by an older
revision of the same stack are also removed. After teardown is
attempted, it uses the still-present workspace-local executable to run
`vm setup --uninstall` and disables lingering only when the DANTE ownership
marker proves this workspace enabled it. It never reinstalls or restarts a
missing daemon during destroy. By default, the DANTE VM working directory is
retained so VM images and build inputs can be reused by a later deploy. Set
`remove_vm_dir: true` to delete the workspace-local `vm` binary, embedded
assets, VM state, images, logs, and build caches after teardown.

Use `deregister-nico-machines` when only Expected Machine records should be
removed while the VM stack and network attachments remain healthy. A workflow
that runs that standalone task before VM teardown can set
`cleanup_expected_machines: false` here to avoid repeating the idempotent
deletes.

Restoring the captured NICo site ConfigMap also removes any test-only insecure
discovery setting or `networks.nico-local-bmc-underlay` table that deploy added,
while preserving values that existed before the task. The restored Vault state
includes all `M` deterministic per-MAC DPU credential locations. The lifecycle
task temporarily reconciles the selected `M-N` locations to clear stale NICo
authentication lockouts.

Expected Machine deletion fails closed before VM destruction so the NICo API
can be retried while the managed hosts still exist. Cleanup inside the VM
client remains best effort across phases. A missing Kubernetes connection does not
prevent network withdrawal or VM destruction, and an earlier cleanup failure
does not prevent later phases from running. A failed image-build process cleanup
or a missing or stopped daemon is reported but does not prevent stack, daemon,
lingering, or requested workspace cleanup from being attempted. The task still
returns an error when any phase cannot be completed. If no complete DANTE
snapshot exists, Kubernetes resources are left unchanged instead of applying a
guessed fallback configuration.

## Parameters

DPF cleanup uses the Kubernetes paths saved during preparation and requires
passwordless sudo. The `kubeconfig_path`, `kubectl_path`, and `sudo_password`
parameters below configure non-DPF cleanup.

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip VM destruction. |
| `dpf.enabled` | boolean | `false` | No | Destroy the DPF VM stack after DPF prerequisite removal. |
| `working_directory` | string | DPF deployment or preparation result in DPF mode; otherwise none | Conditional | Absolute remote NICo VM workspace containing the executable and state. Required when no DPF result supplies it. |
| `remove_vm_dir` | boolean | `false` | No | Remove the complete VM workspace and cached images after non-DPF teardown. DPF requires `false`; use `uninstall-nico-vm-prereqs` after DPF cleanup to remove the workspace. |
| `kubeconfig_path` | string | Empty | No | Remote kubeconfig used to restore NICo Multus state. If unavailable, non-Kubernetes cleanup continues and the task reports incomplete cleanup. |
| `kubectl_path` | string | `/snap/microk8s/current/kubectl` | No | Remote kubectl executable. |
| `sudo_password` | string | `ssh.password` | No | Password used for host bridge cleanup. Passwordless sudo is used when empty. |
| `cleanup_expected_machines` | boolean | `true` | No | Delete Expected Machines recorded as created by the Machine-flow task. No deletion is attempted when that result is absent. |
| `source_path` | string | Result from `configure-nico` or `checkout-nico-source` | Conditional | NICo checkout used to validate the OpenAPI contract when Expected Machines must be deleted. |
| `api_base_url` | string | Private Visualizer NICo REST forward | No | Explicit NICo REST base URL. |
| `api_token_url` | string | Private Visualizer Keycloak forward | No | Explicit OAuth token URL. |
| `api_client_id` | string | Visualizer NICo UI development client ID | No | Provider-admin service-account client ID. |
| `api_client_secret` | string | `NICO_MACHINE_FLOW_CLIENT_SECRET`, then Visualizer setting | Conditional | Provider-admin service-account secret used only when deleting task-created Expected Machines. |
| `api_organization` | string | Visualizer NICo UI organization | No | Organization used in NICo REST paths. |
| `api_insecure_skip_verify` | boolean | `false` | No | Trust a selected lab endpoint with a self-signed TLS certificate. |

## Example

```yaml
tasks:
  destroy-nico-vms:
    working_directory: /home/username1/nico/vm
    remove_vm_dir: false
    kubeconfig_path: /home/username1/.kube/config
```

No confirmation switch is provided: selecting this task is the explicit
instruction to destroy the managed-host VM stack.

## Output

The result records whether the stack, exported networks, NICo-specific Multus
attachments, user daemon, and, when requested, DANTE workspace were removed
successfully, plus the exact Expected Machine IDs deleted before teardown. The
generic Multus addon remains owned by the MicroK8s lifecycle.

Successful DPF cleanup records `stack_removed`, `networks_detached`, and
`multus_removed` as `true`. It retains the VM runtime and workspace, so
`daemon_removed` and `workspace_removed` remain `false`.
