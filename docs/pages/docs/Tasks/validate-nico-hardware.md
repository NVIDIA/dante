<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Validate NICo Hardware Task

## Overview

`validate-nico-hardware` measures explicit TCP reachability gates for BMC,
Redfish, DHCP, PXE, or DPU-facing services. Reachability is not a claim of
complete machine lifecycle validation or certification.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `checks` | list | — | Yes | Hardware-facing endpoints |
| `checks[].name` | string | — | Yes | Descriptive check name |
| `checks[].address` | string | — | Yes | TCP `host:port` |
| `checks[].timeout_seconds` | integer | `5` | No | Connection timeout |

## Example

```yaml
tasks:
  validate-nico-hardware:
    checks:
      - name: lab-bmc-redfish
        address: 192.0.2.20:443
```

## Output

The result records reachability and duration for every configured endpoint.
