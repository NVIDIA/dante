<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Exercise NICo Machine Flow Task

## Overview

With DPF disabled, `exercise-nico-machine-flow` fully onboards only the
managed-host groups that `deploy-nico-vms` did not directly inject. For `machines: M` and
`force_inject: N`, this task owns groups `N+1..M` and proves a safe asynchronous
Machine lifecycle. The task:

1. Issues a short-lived client certificate, reconciles the selected DPU BMC
   per-MAC credentials through Forge's API, and immediately revokes the
   certificate.
2. Polls until exactly one configured NICo Site is visible and its status is
   `Registered`, as required by the Expected Machine create API.
3. Creates, reuses, or updates `M-N` exact Expected Machines using the VM
   topology's BMC MAC addresses, chassis serials, and fallback DPU serials.
4. Persists Site Explorer Machine creation in NICo's site ConfigMap, then
   uses another short-lived client certificate to enable it immediately through
   Forge's `SetDynamicConfig` API and revokes the certificate. The persistent
   setting keeps discovery enabled after a Core restart; teardown restores the
   snapshotted configuration.
5. Issues a fresh short-lived certificate and polls Forge's read-only
   `GetAllExpectedMachinesLinked` API until Core has linked every exact
   Expected Machine to its predicted host candidate, then revokes the
   certificate. This is the pre-PXE Site Explorer readiness barrier.
6. Re-arms the selected blank DPU guests for PXE, then polls their NICo-issued
   machine certificates and agent readiness. The installed DPU runs the real
   Forge Scout exactly once before the DPU agent. Readiness requires Scout
   discovery to have completed, the Machine certificate to verify against the
   live site root installed from PXE, and the agent to have delivered its DHCP
   and host configuration.
   Before preparing host PXE, reads `FindMachinesByIds` directly from Core.
   Hosts in `DPUDiscovering/*` or `DPUInitializing/*` still receive admin-fabric
   setup and the one-shot PXE override, but their power state is left to NICo.
   This prevents a host restart from interrupting NICo's pending power-off
   observation. Undiscovered candidates and Ready hosts retain the normal PXE
   restart; a failed Core read stops before host power mutations.
7. Polls the REST Expected Machines for their final `machineId` associations
   after DPU enrollment. When that field has not converged, the task lists
   REST Machines and requires exactly one record
   from the same Site whose chassis/DMI serial or BMC MAC matches the Expected
   Machine. The pre-PXE predicted Core ID remains evidence and is never treated
   as a REST Machine ID. It then polls the confirmed host Machines to `Ready`.
8. Records the selected host's Linux boot ID, submits one NICo power action,
   and polls both the VM boundary and NICo Machine until the new boot is Ready.
9. Optionally submits one on-demand Machine validation and polls it to a
   terminal state.

The credential operation uses the internal NICo package client rather than the
legacy CLI. Rewriting the selected credentials also clears stale NICo
authentication lockouts left by earlier VM runs, while teardown restores their
exact prior Vault state. If `N == M`, there are no groups to onboard through
the full flow; the task skips REST and VM work but still restores live Site
Explorer Machine creation through Forge for downstream simulator tasks.

Set `register_only: true` to stop after step 5. This mode creates, reuses, or
updates the Expected Machines and proves that Core linked every selected
predicted host,
without rearming DPUs, waiting for REST association, or submitting power and
validation mutations. It is the
fast registration half of an isolated
`exercise-nico-machine-flow`/`deregister-nico-machines` reliability loop.

Set `dpf.enabled: true` to register Expected Machines with NICo REST's
`isDpfEnabled: true`. After step 5, the task waits for NICo/DPF to provision
the three modeled DPUs and verifies their readiness. It then performs step 7
to confirm each host's REST Machine association and `Ready` status, using
`discovery_timeout_seconds` for association and each host's readiness wait.
DPF mode skips steps 6, 8, and 9. `register_only: true` still stops after step 5
without waiting for DPF or host readiness.
The default non-DPF path sends `isDpfEnabled: false` explicitly.

Run DPF-mode `deploy-nico-vms` first. It owns lab configuration, including
Multus/Flannel setup and the BFB readiness gate. Machine flow checks controller
results without patching DPF services or DPU-agent DaemonSets. Native NVUE
configuration and node-local HBN routing must already be correct. Configure
Core through `prepare-nico-lab-config.dpf.enabled: true` and install the DPF
stack before VM deployment.

Readiness checks require the SR-IOV and service-chain DaemonSets to expose the
modeled sysfs mount and complete their rollouts. If the DPU-agent DaemonSet
appears before its native HBN Service, observation waits for that exact Service
for up to 300 one-second intervals before checking agent networking. Other API
errors and invalid node-local routing fail immediately.

NICo API polling is owned by this task; its API clients perform single
observations or mutations. The task runs DPF's bounded readiness waits and
verification scripts through the existing SSH client. The task requires one
attempt by the workflow engine (`max_retries: 1`, `min_successes: 1`, and
`num_executions` no greater than `1`) so the engine cannot repeat an accepted
mutation. Transient GET failures are retried only by the bounded polling
loops; POST and PATCH failures are terminal.

Core Expected Machine link reads also retry gRPC `Unavailable` and
`DeadlineExceeded` failures within `discovery_timeout_seconds`, recording
`ObservationRetry` transitions. Cancellation, authorization errors, and identity
mismatches stop the task. These retries never repeat Expected Machine enrollment
or the Site Explorer configuration mutation.

Session initialization uses the same `poll_interval_seconds` and
`discovery_timeout_seconds` bounds for transient GET failures, including a
REST port-forward restarting after a rollout. Authentication and contract
failures remain terminal. Machine mutations start only after initialization
succeeds and the Site reaches `Registered`. A rollout can leave the Site record
visible while its agent reconnects; the task polls Site reads within
`discovery_timeout_seconds` instead of submitting enrollment during that gap.

The task validates every REST route against the OpenAPI document from the NICo
checkout used for deployment. API credentials and bearer tokens are never
stored in results. Expected Machines created by the task carry DANTE ownership
labels. A later `deregister-nico-machines` task deletes only records whose
result has `created: true` by default; exact pre-existing records are retained.
The VM teardown task retains its compatibility cleanup, but workflows that use
the standalone deregistration task can set
`destroy-nico-vms.cleanup_expected_machines: false`.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip the Machine flow. |
| `working_directory` | string | Result from `deploy-nico-vms` | Conditional | Remote VM workspace. |
| `source_path` | string | Result from `configure-nico` or `checkout-nico-source` | Conditional | NICo checkout containing `rest-api/openapi/spec.yaml`. |
| `site_name` | string | `nico-local-dns-lab` | No | Exact NICo Site name used for Expected Machines. |
| `api_base_url` | string | Private Visualizer NICo REST forward | No | Explicit NICo REST base URL. |
| `api_token_url` | string | Private Visualizer Keycloak forward | No | Explicit OAuth token URL. |
| `api_token_host` | string | `keycloak.nico-rest.svc.cluster.local:8082` | No | HTTP Host used through the Keycloak forward; must match the hostname and port in REST's `externalBaseURL`. Use `keycloak.nico-rest:8082` when REST trusts that short service name. |
| `api_client_id` | string | Visualizer NICo UI development client ID | No | Provider-admin service-account client ID. |
| `api_client_secret` | string | `NICO_MACHINE_FLOW_CLIENT_SECRET`, then Visualizer NICo UI development secret | Conditional | Provider-admin service-account secret. |
| `api_organization` | string | Visualizer NICo UI organization | No | Organization used in NICo REST paths. |
| `api_insecure_skip_verify` | boolean | `false` | No | Trust a selected lab endpoint with a self-signed TLS certificate. |
| `default_bmc_username` | string | `root` | No | Factory BMC username registered on Expected Machines. |
| `default_bmc_password` | string | `factory_password` | No | Factory BMC password; may be supplied by `NICO_VM_BMC_FACTORY_PASSWORD`. |
| `dpu_factory_bmc_password` | string | `0penBmc` | No | Factory DPU BMC root password reconciled through Forge for the `M-N` lifecycle groups. |
| `bmc_image` | string | Embedded VM default | No | BMC image used while recreating blank DPU guests. |
| `dpu_agent_image` | string | Embedded VM default | No | DPU agent image used while recreating blank DPU guests. |
| `dhcp_server_image` | string | Embedded VM default | No | DHCP server image used while recreating blank DPU guests. |
| `register_only` | boolean | `false` | No | Stop after direct Core Expected Machine linkage without DPU rearming, REST association, power, or validation. |
| `dpf.enabled` | boolean | `false` | No | Register DPF Expected Machines, wait for controller provisioning, and verify DPU and enrolled host readiness; `register_only: true` stops after registration. |
| `poll_interval_seconds` | integer | `5` | No | Delay between task-owned observations. |
| `discovery_timeout_seconds` | integer | `900` | No | Session initialization, Site registration, direct Core linkage, REST Expected Machine association, and initial Machine readiness deadline. |
| `dpu_enrollment_timeout_seconds` | integer | `1200` | No | DPU PXE enrollment deadline. |
| `power_timeout_seconds` | integer | `300` | No | Host reboot and post-power NICo readiness deadline. |
| `power_machine_number` | integer | `0` | No | Lifecycle-group host number to power. Zero selects the first group not directly injected. |
| `power_action` | string | `ForceRestart` | No | Supported NICo Machine power action. |
| `acknowledge_attached_instance` | boolean | `false` | No | Acknowledge disruption of an attached Instance. |
| `run_machine_validation` | boolean | `true` | No | Launch and poll one on-demand Machine validation. |
| `validation_timeout_seconds` | integer | `7200` | No | Machine validation deadline. |

## Example

```yaml
tasks:
  exercise-nico-machine-flow:
    working_directory: /home/devtech1/nico/vm
    source_path: /home/devtech1/nico/infra-controller-fork-dante-lab
    site_name: nico-local-dns-lab
    api_client_id: ncx-service
    api_organization: test-org
    max_retries: 1
    min_successes: 1
```

Supply `NICO_MACHINE_FLOW_CLIENT_SECRET` through the DANTE process environment
when the Visualizer configuration does not already contain the development
service-account secret.

`api_organization` must match `deploy-nico-site-agent.organization`; otherwise
the named Site is correctly created in a different organization and cannot
become visible to this task.

## Output

For DPF, the result includes `dpf.ready_dpus` and `dpf.verified` after checking
OperationalReady DPUs, healthy tenant nodes, stable OVS rollout, service images,
and VM/network readiness. Overall success also requires confirmed REST Machine
associations and `Ready` hosts. A failed check fails machine flow and leaves the
target for inspection.
Registration-only runs omit this DPF verification result. Dry-run records the
SSH commands and the planned result without observing remote readiness.

Results are secret-free and include evidence only for the stages performed.
They record the Site, Expected Machine ownership and
`reconciliation_action` (`created`, `unchanged`, `patched`, or
`conflict-recovered`), Core Machine candidate IDs, ordered polling transitions,
and API/VM assertions. Full runs record confirmed REST associations. Non-DPF
runs additionally record DPU machine IDs, before/after host boot IDs, and the terminal
state of on-demand validation when enabled.

DPF settings must use this task’s `dpf` mapping. This replaces the flat
`dpf_*` options; update existing configurations to the nested format.
Omitting `dpf` keeps DPF disabled.
