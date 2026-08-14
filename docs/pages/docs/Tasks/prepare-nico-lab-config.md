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
does not wait for absent peers. The generated Core values use
`nico-api.nico-system.svc.cluster.local` as the API hostname and certificate
DNS name, and derive the initial site domain from `site_name`, so required
placeholders do not reach Helm. It also assigns deterministic service VIPs
from the configured MetalLB ranges, supplies isolated lab-only allocator
ranges, bootstraps an `admin` network segment from the internal lab subnet,
and selects the architecture-specific Kea DHCP hook path on ARM64. These
generated ranges are for functional lab validation, not production network
planning.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `source_path` | string | — | Yes | Authoritative unified checkout |
| `output_path` | string | — | Yes | Detached lab worktree |
| `replace_existing` | boolean | `false` | No | Replace `output_path` only when Git confirms it is a worktree of `source_path` |
| `site_name` | string | — | Yes | Lowercase site identifier |
| `metallb_internal_range` | string | — | Yes | IPv4 CIDR or range for internal service VIPs |
| `metallb_external_range` | string | — | Yes | IPv4 CIDR or range for external service VIPs |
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
    site_name: nico-spark1-lab
    metallb_internal_range: 192.168.49.200-192.168.49.220
    metallb_external_range: 192.168.49.221-192.168.49.230
    schedulable_nodes: 1
```

## Output

The result records the generated source path, site, MetalLB ranges, and
explicit topology.
