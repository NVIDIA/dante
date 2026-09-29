<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Destroy NICo Task

## Overview

`destroy-nico` tears down a NICo lab created by [deploy-nico](deploy-nico.md)
with a single task. It removes the NICo releases, the optional
machine-a-tron, and managed-host VM stacks, the NICo prerequisites, the lab
worktree and images, the MicroK8s cluster, and the registry, in reverse
dependency order. Run analysis always runs at the end. Remove a DANTE-owned
RMS release with the standalone [destroy-rms](destroy-rms.md) task. For a
combined NICo/RMS lab, select `phase: applications` first to stop NICo callers,
remove RMS and its simulators, then run `phase: infrastructure` to remove the
cluster. The default `phase: all` retains the complete NICo teardown.

Like `deploy-nico`, the task runs a fixed, internal sequence of **stages**.
Each stage corresponds to a task that was previously registered separately
(for example `destroy-nico-core` or `destroy-nico-vms`) and is configured
through a nested block under `destroy-nico` that uses the former task name as
its key.

By default the task is **best effort**: a failed stage is logged and later
stages still run, and every failure is returned together. Set
`best_effort: false` to stop at the first failure.

Most destructive stages require `confirm: true` in their block; a stage
without confirmation fails instead of removing anything. Use `skip: true` on a
stage block to retain that resource, for example to keep MicroK8s, the
registry, or the VM runtime for a faster repeat deployment. Individual stages
cannot be run standalone or targeted with `--resume-from`.

When `deploy-nico` ran earlier in the same DANTE process, stages read its
result: the `configure-nico` source path, the VM working directory, and the
Expected Machines that `exercise-nico-machine-flow` created. When
`destroy-nico` runs in a separate process, set `source_path`,
`working_directory`, and the deregistration mode explicitly, as the example
below does.

## Selection Flags

These top-level keys choose which stages run. They should match the
corresponding `deploy-nico` settings. All are optional.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `phase` | string | `all` | `all` runs the complete teardown; `applications` runs through `destroy-nico-core`; `infrastructure` starts with `destroy-nico-prerequisites` and removes the remaining lab/cluster resources. |
| `cluster_backend` | string | `microk8s` | Kubernetes backend used by `deploy-nico`. `microk8s` runs `destroy-nico-microk8s`; `k3s` leaves cluster cleanup to `destroy-nico-lab` (`uninstall_k3s`). Any other value fails task initialization. |
| `dpf_lifecycle.enabled` | boolean | `false` | Select DPF teardown ordering: `destroy-nico-vms` runs after `destroy-nico-prerequisites` (once the DPF operator namespace is gone) instead of before the NICo releases. |
| `machine_a_tron_lifecycle.enabled` | boolean | `false` | Run `destroy-nico-machine-a-tron` after `destroy-nico-openapi` and before the other NICo releases. |
| `vm_lifecycle` | boolean | `true` | Run `deregister-nico-machines`, `destroy-nico-vms`, and `uninstall-nico-vm-prereqs`. |
| `best_effort` | boolean | `true` | Keep running later stages after a stage fails and report every failure. If `false`, stop at the first failure. `analyze-nico-run` always runs. |

`destroy-nico` also accepts the standard task control keys (`run_when`,
`max_retries`, and so on) described in the
[Workflow Reference](../Using%20Dante/workflow-reference.md). A standalone
`phase: all` cleanup can use `run_when: always` after `deploy-nico` so cleanup
runs even after a failed deployment. The phased RMS teardown below uses
`run_when: healthy` to preserve dependencies when an earlier cleanup step fails.

## Stage Execution Order

1. `destroy-nico-openapi`
2. `destroy-nico-machine-a-tron` — only with `machine_a_tron_lifecycle.enabled`
3. `deregister-nico-machines` — only with `vm_lifecycle`
4. `destroy-nico-vms` — only with `vm_lifecycle` and DPF disabled
5. `destroy-nico-site-agent`
6. `destroy-nico-flow`
7. `destroy-nico-rest`
8. `destroy-nico-core`
9. `destroy-nico-prerequisites`
10. `destroy-nico-vms` — only with `vm_lifecycle` and `dpf_lifecycle.enabled`
11. `destroy-nico-lab`
12. `destroy-nico-microk8s` — only with `cluster_backend: microk8s`
13. `destroy-nico-registry`
14. `uninstall-nico-vm-prereqs` — only with `vm_lifecycle`

`analyze-nico-run` always runs last, after the selected sequence completes or
stops. `phase: applications` selects stages 1–8. `phase: infrastructure` selects
stages 9–14; with DPF enabled, its VM cleanup therefore stays after prerequisite
removal. Results from the applications invocation remain available when the
same workflow invokes the infrastructure phase.

### Teardown with RMS

Merge this workflow into a complete NICo workspace whose nested destruction
stages have their required confirmations. Keep the cluster and simulator alive
until RMS has stopped. `best_effort: false` stops a failed application teardown
before later stages; `run_when: healthy` prevents subsequent tasks from removing
RMS or cluster prerequisites after that failure.

```yaml
tasks:
  destroy-nico:
    best_effort: false
    run_when: healthy
  destroy-rms:
    namespace: rack-manager
    release: rack-manager
    clients_detached: false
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

RMS's caller check stays enabled: the applications phase must remove `nico-api`
before `destroy-rms` proceeds. Stop any other RMS clients before this workflow.
For a partial-installation recovery that no longer has a healthy workflow
state, diagnose the failed stage and rerun the appropriate teardown workflow.
In either explicit phase, DANTE skips Expected Machine API cleanup only after
verifying that the NICo REST namespace is absent, or that the local MicroK8s
installation is physically absent when no remote kubeconfig was specified.
VM and release removal still run. A terminating namespace, permission error,
or connection failure does not establish absence. This also permits deferred
DPF VM cleanup after the applications phase has removed the API.

## Parameters

In addition to the [selection flags](#selection-flags), `destroy-nico` accepts
one nested block per stage. Every block is optional; a stage without a block
runs with the defaults below. Parameter names in the tables are relative to
the stage block:

```yaml
tasks:
  destroy-nico:
    destroy-nico-core:
      confirm: true
```

Values marked (secret) are redacted from reports. Where an environment alias
is listed, the value can be supplied through that process environment variable
instead of the workspace file.

### Release and Simulator Stages

#### `destroy-nico-openapi`

Removes the Swagger UI container and browser-mock assets created by
`deploy-nico-openapi`. A same-named container is removed only when it carries
the DANTE ownership label, and the asset directory only when it has the exact
DANTE owner marker. The DANTE-side SSH listener ends with the DANTE process.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo OpenAPI container cleanup |
| `confirm` | boolean | `false` | Required confirmation before removing the DANTE-owned NICo OpenAPI container |
| `container_name` | string | `dante-nico-openapi` | DANTE-owned Swagger UI container name on the remote NICo host |

#### `destroy-nico-machine-a-tron`

Runs only with `machine_a_tron_lifecycle.enabled`. Runs the upstream
`helm-prereqs/cleanup-machine-a-tron.sh` contract: it uninstalls
Machine-a-Tron and, unless a matching `keep_*` option is set, resets the NICo
machine graph, removes simulator DPF custom resources, reverts the NICo Core
BMC proxy configuration, and deletes Machine-a-Tron BMC credentials from
Vault. It runs before the NICo releases because the cleanup needs PostgreSQL,
Vault, and the NICo API configuration.

!!! danger

    This stage is only safe for simulation-only clusters. Its default database
    cleanup truncates all NICo machine inventory, including inventory for real
    hardware. `confirm: true` is required.

Shared cleanup uses the canonical namespaces `nico-system`, `postgres`,
`vault`, and `dpf-operator-system`; `namespace` selects only the
Machine-a-Tron namespace. Without a Helm release, a DANTE cleanup marker, or
`force_cleanup_without_release`, the stage only verifies the requested
cleanup state. `delete_namespace` cannot be combined with a `keep_*` option.
`source_path` defaults to the deploy-side `configure-nico` result when both
tasks run in the same process.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip Machine-a-Tron cleanup |
| `confirm` | boolean | `false` | Required acknowledgement that this simulation-only cleanup truncates all NICo machine inventory |
| `source_path` | string | — | NICo deployment source containing helm-prereqs/cleanup-machine-a-tron.sh |
| `namespace` | string | `nico-mat` | Machine-a-Tron Kubernetes namespace; shared dependency namespaces remain canonical |
| `force_cleanup_without_release` | boolean | `false` | If true, permit global cleanup without a Helm release or DANTE retry marker after an interrupted upstream setup |
| `delete_namespace` | boolean | `false` | If true, delete the Machine-a-Tron namespace; cannot be combined with a keep option |
| `wait_timeout_seconds` | integer | `300` | Maximum time to wait for NICo Core readiness and Machine-a-Tron namespace deletion |
| `keep_database` | boolean | `false` | If true, preserve the NICo machine graph instead of truncating simulation inventory |
| `keep_nico_core_config` | boolean | `false` | If true, preserve the Machine-a-Tron BMC proxy settings in NICo Core |
| `keep_vault_credential` | boolean | `false` | If true, preserve Machine-a-Tron site, factory, and per-MAC BMC credentials in Vault |
| `keep_dpf_custom_resources` | boolean | `false` | If true, preserve DPF custom resources created for simulated machines |

#### `destroy-nico-site-agent`

Uninstalls the NICo site-agent Helm release.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo site-agent cleanup |
| `confirm` | boolean | `false` | Required acknowledgement for destructive NICo site-agent cleanup |
| `wait_timeout_seconds` | integer | `300` | Maximum time to wait for the Helm uninstall |

#### `destroy-nico-flow`

Uninstalls NICo Flow and removes the `flow` namespace.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo Flow cleanup |
| `confirm` | boolean | `false` | Required acknowledgement for destructive NICo Flow cleanup |
| `wait_timeout_seconds` | integer | `300` | Maximum time to wait for the Helm uninstall and namespace deletion |

#### `destroy-nico-rest`

Stops the DANTE-owned REST endpoint forwards and the restricted Kubernetes
status proxy (signaled only when its recorded process identity matches),
uninstalls the NICo REST and Temporal releases, performs the repository's
optional Keycloak cleanup, and removes their namespaces.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo REST and Temporal cleanup |
| `confirm` | boolean | `false` | Required acknowledgement for destructive NICo REST cleanup |
| `source_path` | string | — | NICo deployment source containing optional Keycloak cleanup |
| `wait_timeout_seconds` | integer | `300` | Maximum time to wait for release and namespace deletion |

#### `destroy-nico-core`

Uninstalls the NICo Core Helm release.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo Core cleanup |
| `confirm` | boolean | `false` | Required acknowledgement for destructive NICo Core cleanup |
| `wait_timeout_seconds` | integer | `300` | Maximum time to wait for the Helm uninstall |

### VM Lifecycle Stages

#### `deregister-nico-machines`

Runs with `vm_lifecycle`. Deletes Expected Machine records without changing
the VMs, networks, Multus, or the NICo control plane. By default it deletes the
explicit `expected_machine_ids` plus the records marked `created: true` by
`exercise-nico-machine-flow` in the same process; reused records are never
selected. `deregister_all: true` instead deletes every Expected Machine in the
exact configured Site, which is useful for an isolated test Site when no deploy
result is available. Deletes accept `204` and `404`, so repeated cleanup is
safe.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo Expected Machine deregistration |
| `expected_machine_ids` | list of string | — | Explicit Expected Machine IDs to delete in addition to task-created IDs from exercise-nico-machine-flow |
| `deregister_all` | boolean | `false` | Delete every Expected Machine registered to the exact configured Site instead of only explicit or task-created IDs |
| `source_path` | string | — | Unified NICo checkout used to validate the deployed OpenAPI contract |
| `site_name` | string | `nico-local-dns-lab` | Exact NICo Site whose Expected Machines may be enumerated when deregister_all is true |
| `api_base_url` | string | — | Optional NICo REST base URL; defaults to the private Visualizer REST forward |
| `api_token_url` | string | — | Optional Keycloak token URL; defaults to the private Visualizer Keycloak forward |
| `api_client_id` | string | — | Optional provider-admin service-account client ID; defaults to NICo UI development auth |
| `api_client_secret` | string | — | Optional provider-admin service-account secret; defaults to NICo UI development auth (secret) Environment alias: `NICO_MACHINE_FLOW_CLIENT_SECRET`. |
| `api_organization` | string | — | NICo organization used in REST paths; defaults to the NICo UI organization |
| `api_insecure_skip_verify` | boolean | `false` | Allow an explicitly trusted lab endpoint with a self-signed TLS certificate |
| `poll_interval_seconds` | integer | `5` | Seconds between task-owned Site visibility observations |
| `discovery_timeout_seconds` | integer | `900` | Maximum seconds to wait for the exact Site when deregister_all is true |

#### `destroy-nico-vms`

Runs with `vm_lifecycle`. Without DPF, it runs before the NICo releases: it
deletes Expected Machines created by `exercise-nico-machine-flow` (unless
`cleanup_expected_machines: false`), stops workspace-owned DPU image builds,
restores every NICo resource snapshotted by `deploy-nico-vms`, withdraws the
exported networks, destroys the VM stack, removes the user daemon, and
restores owned lingering. Expected Machine deletion fails closed before VM
destruction; later cleanup phases are best effort and all failures are
reported. The VM working directory is retained unless `remove_vm_dir: true`.

With `dpf_lifecycle.enabled` (and `dpf.enabled` in this block), it runs after
`destroy-nico-prerequisites`, because DPF cleanup requires the
`dpf-operator-system` namespace to be gone. It restores owned attachments,
removes the modeled VM networks and the MicroK8s settings the DPF runtime
added, and retains MicroK8s, images, the VM daemon, and the DPF build cache.
DPF mode requires `remove_vm_dir: false`; set
`uninstall-nico-vm-prereqs.remove_vm_dir: true` to remove the workspace and
caches. Set `cleanup_expected_machines: false` when REST has already been
removed or `deregister-nico-machines` handled the records.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `dpf` | object | — | Optional modeled-DPU cleanup |
| `dpf.enabled` | boolean | `true` | Destroy the DPF modeled VM stack and restore owned attachments after DPF prerequisites are removed |
| `skip` | boolean | `false` | If true, skip NICo managed-host VM destruction |
| `working_directory` | string | — | Absolute remote NICo VM working directory containing the workspace-local vm binary and state |
| `remove_vm_dir` | boolean | `false` | If true, remove the NICo VM working directory and its cached images after teardown |
| `kubeconfig_path` | string | — | Remote kubeconfig used to remove NICo Multus attachments before VM teardown |
| `kubectl_path` | string | `/snap/microk8s/current/kubectl` | Remote kubectl executable used for NICo attachment cleanup |
| `sudo_password` | string | — | Optional sudo password for Multus and host bridge cleanup; defaults to ssh.password (secret) Environment alias: `NICO_VM_SUDO_PASSWORD`. |
| `cleanup_expected_machines` | boolean | `true` | Delete Expected Machines explicitly recorded as created by exercise-nico-machine-flow before VM teardown |
| `source_path` | string | — | Unified NICo checkout used to validate the deployed OpenAPI contract during Expected Machine cleanup |
| `api_base_url` | string | — | Optional NICo REST base URL; defaults to the private Visualizer REST forward |
| `api_token_url` | string | — | Optional Keycloak token URL; defaults to the private Visualizer Keycloak forward |
| `api_client_id` | string | — | Optional provider-admin service-account client ID; defaults to NICo UI development auth |
| `api_client_secret` | string | — | Optional provider-admin service-account secret; defaults to NICo UI development auth (secret) Environment alias: `NICO_MACHINE_FLOW_CLIENT_SECRET`. |
| `api_organization` | string | — | NICo organization used in REST paths; defaults to the NICo UI organization |
| `api_insecure_skip_verify` | boolean | `false` | Allow an explicitly trusted lab endpoint with a self-signed TLS certificate |

#### `uninstall-nico-vm-prereqs`

Runs last with `vm_lifecycle`. Removes the direct apt packages that
`install-nico-vm-prereqs` recorded as DANTE-installed (pre-existing packages
are retained, and `apt autoremove` is never run), the HashiCorp apt source, the
DANTE-owned AppArmor and udev policy, device ACLs, the ARM64 daemon affinity
drop-in and launcher, DANTE-added `kvm` group membership, and owned user
lingering. It delegates daemon removal to the workspace-local
`vm setup --uninstall` and fails if the daemon unit remains but that executable
is missing. Before real removal, it simulates apt's plan and fails if apt would
remove any package outside the ownership marker.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo VM prerequisite removal |
| `working_directory` | string | — | Absolute remote NICo VM working directory managed by this task |
| `remove_vm_dir` | boolean | `false` | If true, remove the NICo VM working directory and its cached images after prerequisite cleanup |
| `runtime_user_id` | integer | `0` | UID whose DANTE AppArmor, udev, KVM, and vhost-vsock configuration is removed; zero selects the SSH user UID |
| `sudo_password` | string | — | Optional sudo password for apt and host-policy cleanup; defaults to ssh.password (secret) Environment alias: `NICO_VM_SUDO_PASSWORD`. |

### Platform Stages

#### `destroy-nico-prerequisites`

Runs `helm-prereqs/clean.sh` from the NICo deployment source after the
application releases are removed.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo prerequisite cleanup |
| `confirm` | boolean | `false` | Required acknowledgement for destructive NICo prerequisite cleanup |
| `source_path` | string | — | NICo deployment source containing helm-prereqs/clean.sh |

#### `destroy-nico-lab`

Performs explicitly selected cleanup: runs the upstream NICo cleaner, removes
the generated lab worktree and optionally the authoritative checkout, removes
Docker image tags under `image_repository_prefix`, prunes build cache matching
`build_cache_filter`, uninstalls K3s, and removes the registry container (its
data volume is retained). Image cleanup is repository-scoped; shared parent
layers that Docker cannot attribute to NICo are retained.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo lab cleanup |
| `confirm` | boolean | `false` | Required acknowledgement for destructive NICo lab cleanup |
| `clean_nico` | boolean | `true` | Run helm-prereqs/clean.sh before removing the generated worktree |
| `source_path` | string | — | Authoritative unified checkout used to remove the lab worktree and optionally clean NICo |
| `lab_source_path` | string | — | Detached lab worktree created by prepare-nico-lab-config |
| `remove_source` | boolean | `false` | Remove the authoritative checkout after removing its generated lab worktree |
| `remove_images` | boolean | `false` | Remove Docker image tags whose repository is under image_repository_prefix |
| `image_repository_prefix` | string | — | Exact NICo Docker repository prefix to remove, for example nico-host-1:5000/nico |
| `remove_build_cache` | boolean | `false` | Prune unused Docker builder cache matching build_cache_filter |
| `build_cache_builder` | string | `dante-nico` | Dedicated Docker Buildx builder to remove with its NICo-owned cache |
| `build_cache_filter` | string | `description~=nico\|infra-controller` | Docker builder cache ownership filter used when remove_build_cache is true |
| `sudo_password` | string | — | Optional sudo password for exact-path cleanup; defaults to ssh.password (secret) Environment alias: `NICO_SUDO_PASSWORD`. |
| `uninstall_k3s` | boolean | `false` | Run the official K3s uninstall script on this host |
| `k3s_role` | string | `server` | K3s role on this host: server or agent |
| `remove_registry` | boolean | `false` | Remove the NICo registry container; its persistent data volume is retained |
| `registry_name` | string | `nico-registry` | Registry container to remove |
| `use_sudo` | boolean | `true` | Use sudo when uninstalling K3s |

#### `destroy-nico-microk8s`

Runs when `cluster_backend: microk8s`. Resets the DANTE-owned MicroK8s cluster
and can remove the snap, managed command wrappers, kubeconfig, and the DANTE
sysctl file. Do not use it against a shared or externally managed MicroK8s
cluster.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip MicroK8s cleanup |
| `sudo_password` | string | — | Optional sudo password for the MicroK8s host; defaults to ssh.password (secret) Environment alias: `NICO_SUDO_PASSWORD`. |
| `confirm` | boolean | `false` | Required acknowledgement that Dante owns the MicroK8s cluster state |
| `reset` | boolean | `true` | Reset MicroK8s and destroy storage owned by the NICo cluster |
| `remove_snap` | boolean | `false` | Also remove the MicroK8s snap after resetting the cluster |

#### `destroy-nico-registry`

Removes the explicitly named registry container and, by default, its data
volume for a clean rebuild.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo registry cleanup |
| `confirm` | boolean | `false` | Required acknowledgement for destructive registry cleanup |
| `name` | string | `nico-registry` | Exact Docker registry container to remove |
| `data_volume` | string | `nico-registry-data` | Exact Docker volume used by the registry |
| `remove_data_volume` | boolean | `true` | Remove the registry data volume as well as the container |

### Reporting Stage

#### `analyze-nico-run`

Always runs last, even when `best_effort: false` stopped the sequence. It
writes the same portable `analysis/` bundle as the
[`deploy-nico` analysis stage](deploy-nico.md#analyze-nico-run), using the
`deploy-nico` result from the same process when available and recording
destroy outcomes.

| Parameter | Type | Default | Description |
| --- | --- | --- | --- |
| `skip` | boolean | `false` | If true, skip NICo lifecycle analysis generation |
| `title` | string | `NICo Full Lifecycle Run Analysis` | Title displayed in the Visualizer Analysis tab |
| `output_dir` | string | — | Analysis output directory; defaults to the analysis directory beside the active engine report |
| `include_system_snapshot` | boolean | `true` | Capture a read-only system snapshot from the remote NICo host |
| `include_system_artifacts` | boolean | `true` | Capture detailed host, Docker, GPU, network, and MicroK8s command output from the remote NICo host |
| `include_metrics` | boolean | `true` | Export the in-process DANTE metrics snapshot into the portable analysis bundle |
| `registry_name` | string | `nico-registry` | Registry container included in the system snapshot |

## Example

This example is based on
[`dante-destroy-nico-microk8s.yaml`](https://github.com/NVIDIA/dante/blob/main/docs/examples/dsx/dante-destroy-nico-microk8s.yaml).
It performs a clean-room teardown of a MicroK8s deployment with the VM
lifecycle. Use the same `global`, `k8s`, and `ssh` settings as the
[deploy-nico example](deploy-nico.md#example).

```yaml
global:
  environment: microk8s
  exec_mode: standard
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

k8s:
  kubeconfig_path: /home/username1/.kube/config

ssh:
  ip_address: nico-host-1

tasks:
  destroy-nico:
    run_when: always
    cluster_backend: microk8s
    dpf_lifecycle:
      enabled: false
    machine_a_tron_lifecycle:
      enabled: false
    vm_lifecycle: true
    best_effort: true

    destroy-nico-openapi:
      confirm: true
      container_name: dante-nico-openapi

    deregister-nico-machines:
      source_path: /home/username1/nico/infra-controller-fork-dante-lab
      site_name: nico-workspace-1-lab
      deregister_all: true

    destroy-nico-vms:
      working_directory: /home/username1/nico/vm
      kubeconfig_path: /home/username1/.kube/config
      kubectl_path: /snap/microk8s/current/kubectl
      cleanup_expected_machines: false

    destroy-nico-site-agent:
      confirm: true

    destroy-nico-flow:
      confirm: true

    destroy-nico-rest:
      confirm: true
      source_path: /home/username1/nico/infra-controller-fork-dante-lab

    destroy-nico-core:
      confirm: true

    destroy-nico-prerequisites:
      confirm: true
      source_path: /home/username1/nico/infra-controller-fork-dante-lab

    destroy-nico-lab:
      confirm: true
      clean_nico: false
      source_path: /home/username1/nico/infra-controller-fork
      lab_source_path: /home/username1/nico/infra-controller-fork-dante-lab
      remove_source: true
      remove_images: true
      image_repository_prefix: nico-host-1:5000/nico
      remove_build_cache: true
      build_cache_builder: dante-nico-nico-host-1

    destroy-nico-microk8s:
      confirm: true
      reset: true
      remove_snap: true

    destroy-nico-registry:
      confirm: true
      name: nico-registry
      data_volume: nico-registry-data
      remove_data_volume: true

    uninstall-nico-vm-prereqs:
      working_directory: /home/username1/nico/vm

    analyze-nico-run:
      title: NICo MicroK8s Destroy

workflows:
  destroy-nico-microk8s:
    - destroy-nico

  # Remove the NICo workloads and VM stack but keep the expensive host-side
  # inputs (source checkouts, images, build cache, MicroK8s, registry, and the
  # VM runtime) for a faster repeat deployment.
  destroy-nico-microk8s-warm:
    - name: destroy-nico
      config:
        destroy-nico-lab:
          remove_source: false
          remove_images: false
          remove_build_cache: false
        destroy-nico-microk8s:
          reset: false
          remove_snap: false
        destroy-nico-registry:
          skip: true
        uninstall-nico-vm-prereqs:
          skip: true
```

Run it with:

```bash
./src/dante/dante execute \
  --workspace /path/to/nico-workspace \
  --config dante.yaml \
  --workflow destroy-nico-microk8s
```

For a DPF deployment, set `dpf_lifecycle.enabled: true` and
`destroy-nico-vms.dpf.enabled: true`; see
[`dante-nico-dpf.yaml`](https://github.com/NVIDIA/dante/blob/main/docs/examples/dsx/dante-nico-dpf.yaml).
If mock AI-factory data was populated, run `destroy-mock-aifactory-data`
before `destroy-nico`, because it needs the NICo PostgreSQL databases.

## Output

The task records one result, `destroy-nico`, with one field per stage keyed by
the stage block names. A stage field is empty when the stage was not selected
or not reached. Each stage result is the structure the former standalone task
produced, for example:

| Stage | Result highlights |
| --- | --- |
| `destroy-nico-openapi` | `container_name`, `removed` |
| `destroy-nico-machine-a-tron` | `source_path`, `release`, `namespace`, `removed`, `namespace_removed` |
| `deregister-nico-machines` | All-Site mode, resolved Site, selected and removed Expected Machine IDs, secret-free API evidence |
| `destroy-nico-vms` | `stack_removed`, `networks_detached`, `multus_removed`, `daemon_removed`, `workspace_removed`, deleted Expected Machine IDs |
| `uninstall-nico-vm-prereqs` | Daemon removal, package removal, and workspace deletion status |
| `destroy-nico-lab` | Each completed cleanup action and the number of image tags removed |

In `dry-run` mode, each stage records its intended operations without
contacting the host or cluster.
