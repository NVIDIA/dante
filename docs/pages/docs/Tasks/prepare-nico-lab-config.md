<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Prepare NICo Lab Config Task

## Overview

`prepare-nico-lab-config` creates a detached Git worktree so the authoritative
NICo checkout remains unchanged. It explicitly reduces PostgreSQL and Vault to
one replica, changes the upstream schedulable-node preflight gate, assigns a
site identity, and creates explicit L2 MetalLB pools for a non-high-availability
lab. When `vault_replicas` is `1`, it also removes multi-node `retry_join`
stanzas and lowers the Raft autopilot quorum to one so the standalone lab pod
does not wait for absent peers. For Vault unsealing, it rewrites the legacy
fixed-three-pod script for one pod, or preserves the recognized replica-aware
script that derives pod ordinals from the Vault StatefulSet. Unknown or
partially matching unseal scripts fail preparation instead of silently leaving
multi-pod assumptions in a single-replica lab. The generated Core values use
`nico-api.nico-system.svc.cluster.local` as the API certificate DNS name and
uses absolute `*.svc.cluster.local.` names for runtime service connections.
The dynamic prerequisites template accepts either `https://vault.vault:8200`
or `https://vault.vault.svc.cluster.local:8200` and normalizes it to
`https://vault.vault.svc.cluster.local.:8200`, leaving the token lookup template
unchanged. An already-absolute address is preserved; unrecognized addresses
still fail preparation.
It also configures the PostgreSQL operator with the absolute `cluster.local.`
domain, and rewrites REST, mock-data, and Machine-a-Tron runtime endpoints,
including the Machine-a-Tron BMC mock, to rooted service names. It derives the
initial site domain from `site_name`, so required placeholders do not reach
Helm. It also assigns deterministic service VIPs
from the configured MetalLB ranges, supplies isolated lab-only allocator
ranges, and creates separate `admin` and `oob` underlay network segments from
explicit CIDRs instead of reusing a MetalLB L2 subnet. Each lab network uses
its first host as its gateway and reserves the first five addresses. The task
rejects IPv6, non-network CIDRs, undersized CIDRs, and overlaps between the lab
networks or MetalLB pools. It also selects the architecture-specific Kea DHCP
hook path. For NICo revisions whose template places `datacenter_asn` under
`[machine_state_controller]`, it relocates that assignment into TOML root scope
so Core uses the configured FNN datacenter ASN instead of silently falling back
to its default. These generated ranges are for functional lab validation, not
production network planning.

When the selected NICo chart uses `pods.mat-0`, the generated worktree also
normalizes the machine-a-tron values and installer to that pod key. The BMC
proxy FQDN, Deployment rollout, TLS Secret, Certificate readiness check, and
diagnostic log lookup then target the actual suffixed `mat-0` resources. The
installer injects the BMC proxy FQDN from its runtime `MAT_NAMESPACE`, so a
custom runtime namespace remains namespace-correct.

By default, the generated Core site TOML sets the root
`allow_insecure_discovery = true` before its first table. A Kubernetes
machine-a-tron pod multiplexes its simulated machines through one source IP,
so Core's production discovery check cannot associate that shared source IP
with each simulated machine's selected interface. This setting makes Core use
the interface ID supplied by machine-a-tron. It weakens discovery identity
validation and is strictly for test environments; never use this generated lab
configuration for production or real-hardware discovery. The task leaves an
existing root `true` assignment unchanged and fails instead of rewriting root
`false`, nested, duplicate, malformed, or non-boolean assignments.

Set `dpf_enabled: true` to activate the upstream `#dpf#` Core TOML block
(`[dpf].enabled = true`, including its image pull secret setting). DPF mode
uses root `allow_insecure_discovery = false`, matching the `nico-local-dpf`
example's source-IP discovery validation. It rejects an existing conflicting
root `true` assignment. Existing DPF service settings are preserved; missing
or ambiguous DPF templates are rejected. The default `false` leaves the
template's DPF settings unchanged.

This option prepares NICo configuration only. Install and configure the DPF
operator, CRDs, DPUCluster, images, and required pull secrets before deploying
Core from these values. It does not port the DPF VM or image workflow.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `source_path` | string | — | Yes | Authoritative unified checkout |
| `output_path` | string | — | Yes | Detached lab worktree |
| `replace_existing` | boolean | `false` | No | Replace `output_path` only when Git confirms it is a worktree of `source_path` |
| `dpf_enabled` | boolean | `false` | No | Activate Core's DPF configuration and use secure discovery; requires the DPF stack before Core deployment |
| `site_name` | string | — | Yes | Lowercase site identifier |
| `metallb_internal_range` | string | — | Yes | IPv4 CIDR or range for internal service VIPs |
| `metallb_external_range` | string | — | Yes | IPv4 CIDR or range for external service VIPs |
| `lab_admin_cidr` | string | `192.168.176.0/24` | No | Isolated IPv4 CIDR for the generated `networks.admin` segment |
| `lab_oob_cidr` | string | `10.96.64.0/24` | No | Isolated IPv4 CIDR for the generated `networks.oob` underlay segment |
| `schedulable_nodes` | integer | `2` | No | Lab preflight minimum |
| `postgres_replicas` | integer | `1` | No | Non-HA PostgreSQL replicas |
| `vault_replicas` | integer | `1` | No | Non-HA Vault replicas |

## Example

```yaml
tasks:
  prepare-nico-lab-config:
    source_path: /opt/nico/infra-controller
    output_path: /opt/nico/infra-controller-dante-lab
    replace_existing: true
    site_name: nico-local-lab
    metallb_internal_range: 192.168.49.200-192.168.49.220
    metallb_external_range: 192.168.49.221-192.168.49.230
    lab_admin_cidr: 192.168.176.0/24
    lab_oob_cidr: 10.96.64.0/24
    schedulable_nodes: 1
```

`reserve_first: 5` and the IPv4 broadcast address are unavailable for dynamic
allocation. The task verifies that at least one address remains. The
machine-a-tron installer performs the fleet-specific capacity check; for
example, 10 hosts with two DPUs per host require at least 30 allocatable
addresses in each lab CIDR.

The canonical VM-backed NICo workspace overrides these generic defaults with
`lab_admin_cidr: 192.168.49.0/24` and `lab_oob_cidr: 192.168.50.0/24`, while
placing MetalLB on `192.168.176.0/24`. This must happen before Core's first
deployment because NICo bootstraps configuration-defined NetworkSegments only
when it initializes the site database.

## Output

The result records the generated source path, site, MetalLB ranges, lab admin
and OOB CIDRs, explicit topology, and `dpf_enabled`.

For DPF configuration and enrollment, add these settings to the corresponding
tasks in your lab workspace:

```yaml
tasks:
  prepare-nico-lab-config:
    dpf_enabled: true
  exercise-nico-machine-flow:
    dpf_enabled: true
    register_only: true
```

Deploy Core using the generated checkout through `configure-nico` and
`deploy-nico-core`. Each task owns its flag independently; enrollment does not
read configuration from the lab preparation task.
