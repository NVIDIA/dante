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

Set `dpf.enabled: true` to activate the `#dpf#` Core TOML block
(`[dpf].enabled = true`, including its image pull secret setting). DPF mode
uses root `allow_insecure_discovery = false` to retain source-IP discovery
validation. It rejects an existing conflicting
root `true` assignment. Missing or ambiguous DPF templates are rejected. The
default `false` leaves the template's DPF settings unchanged.

When `build-nico-images` has published DPF artifacts in the same workflow,
preparation uses its registry, image tag, and chart references for the DPU
agent, DHCP server, FMDS, OpenTelemetry collector, and transceiver exporter.
The `dpf.service_registry`, `dpf.helm_repository`, `dpf.image_tag`, and
`dpf.chart_version` options override those defaults. Supply all four when
using prebuilt artifacts without a build result. If none is supplied and no
DPF build result exists, the source configuration's service settings remain unchanged.
Unrelated service values are preserved. These endpoints must be reachable
from the DPU nodes and DPF controllers; preparation does not configure their
registry transport or trust.

Set `dpf.bfb_url` to select a published BlueField-3 boot image independently
of the service image settings. The URL must use HTTP(S) and cannot contain
embedded credentials. Preparation records the URL in Core's configuration;
it does not build or publish the boot image.

This option prepares NICo configuration only. Install and configure the DPF
operator, CRDs, DPUCluster, images, and required pull secrets before deploying
Core from these values. For the modeled DPU workflow, follow this task with
[prepare-nico-dpf](prepare-nico-dpf.md) before prerequisite and Core deployment.
That task selects the modeled BFB and network-local image/chart endpoints,
replacing these generic DPF service endpoint settings in the prepared checkout.

### Separately deployed RMS

Set `rms.api_url` to connect Core to RMS installed by
[deploy-nico-rms](deploy-nico-rms.md). Preparation writes the upstream chart's
`nico-api.rms.enabled`, `apiUrl`, and `enforceTls` values into the detached
worktree before `configure-nico` and `deploy-nico-core` run. An empty URL leaves
the existing configuration unchanged. HTTP requires the explicit lab opt-in
`rms.enforce_tls: false`; HTTPS is the default requirement. HTTPS also requires
RMS and Core to have compatible certificates and trust configured separately.

The upstream NICo API chart must expose these RMS values. Preparation rejects
an unsupported chart or an existing RMS definition in the site TOML, because
site TOML would take precedence over the requested chart values. Other site
settings and component-manager backends remain as configured by the source
chart. The reviewed NICo revision `956544eb66ab86b60df9452d9ec649a711f82304`
already enables the component manager with RMS backends by default.

Keep `NICO_SKIP_RMS: "true"` in the prerequisite install environment when DANTE
owns the separate RMS release. The reviewed revision's installer does not
contain a bundled RMS install phase; this variable also states that intent for
installer versions that support it. This task configures the connection only;
it does not enroll simulated racks or prove hardware operations.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `source_path` | string | — | Yes | Authoritative unified checkout |
| `output_path` | string | — | Yes | Detached lab worktree |
| `replace_existing` | boolean | `false` | No | Replace `output_path` only when Git confirms it is a worktree of `source_path` |
| `dpf.enabled` | boolean | `true` | No | Activate Core's DPF configuration and use secure discovery; requires the DPF stack before Core deployment |
| `dpf.service_registry` | string | DPF build result | No | Registry/repository prefix reachable by DPU nodes, such as `registry.example:5000/nico` |
| `dpf.helm_repository` | string | DPF build result | No | OCI repository reachable by DPF controllers, such as `oci://registry.example:5000/nico` |
| `dpf.image_tag` | string | DPF build result | No | Tag for the five DPF service images |
| `dpf.chart_version` | string | DPF build result | No | Complete SemVer version without a `v` prefix for the four service charts |
| `dpf.bfb_url` | string | — | No | Published HTTP(S) DPU OS/BFB image URL used for BlueField-3 provisioning |
| `rms.api_url` | string | Empty; source unchanged | No | RMS HTTP(S) service URL without credentials, query, fragment or subpath; enables the chart's RMS client |
| `rms.enforce_tls` | boolean | `true` | No | Require HTTPS; explicitly set `false` for a plaintext isolated lab |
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

For the separate development RMS release, add this mapping to that task:

```yaml
    rms:
      api_url: http://rms-api-server.rack-manager.svc.cluster.local:8801
      enforce_tls: false
```

Deploy RMS before the Core rollout when the workflow must finish with its RMS
endpoint available. Ensure both workloads can reach the cluster Service network.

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
and OOB CIDRs, explicit topology, `dpf_enabled`, and the requested `rms_api_url`
and `rms_enforce_tls`. The RMS fields describe configuration intent, not a live
connectivity check.

For DPF configuration and enrollment, add these settings to the corresponding
tasks in your lab workspace:

```yaml
tasks:
  build-nico-images:
    dpf:
      enabled: true
      chart_version: "0.1.0"
      build_version: "v0.0.0-dante"
  prepare-nico-lab-config:
    dpf:
      enabled: true
  deploy-nico-prerequisites:
    dpf:
      enabled: true
      dpu_interface: nico-vm-oob
      dpu_cluster_vip: 192.168.50.232
  exercise-nico-machine-flow:
    dpf:
      enabled: true
    register_only: true
```

Deploy Core using the generated checkout through `configure-nico` and
`deploy-nico-core`. Each task owns its flag independently; enrollment does not
read configuration from the lab preparation task.
Use `prepare-nico-dpf` to create the interface before the DPF prerequisites
installer. Merge these options into a complete workspace; this
fragment does not define the remaining task parameters or workflow order.

DPF settings must use this task’s `dpf` mapping. This replaces the flat
`dpf_*` options; update existing configurations to the nested format.
Omitting `dpf` keeps DPF enabled (its default).
