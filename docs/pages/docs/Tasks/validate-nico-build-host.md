<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Validate NICo Build Host Task

## Overview

`validate-nico-build-host` checks the unified NICo checkout, operating system,
architecture, required commands, and free disk space before a build starts.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `source_path` | string | — | Yes | Unified `infra-controller` checkout |
| `minimum_disk_gb` | integer | `150` | No | Minimum free build-filesystem space |
| `require_linux` | boolean | `true` | No | Require a Linux host |
| `commands` | list of strings | `git`, `make`, `docker` | No | Required host commands |

## Example

```yaml
tasks:
  validate-nico-build-host:
    source_path: /opt/nico/infra-controller
    minimum_disk_gb: 150
```

## Output

The result records the operating system, architecture, free disk space, and
commands found.
