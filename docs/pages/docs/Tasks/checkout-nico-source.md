<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Checkout NICo Source Task

## Overview

`checkout-nico-source` prepares the unified `infra-controller` checkout used by
the NICo build and deployment tasks. Existing checkouts must be clean and must
have the configured repository as their `origin`. The task checks out a
detached revision and reports the resolved commit.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `repository` | string | — | Yes | Unified NICo Git repository |
| `revision` | string | — | Yes | Branch, tag, or commit to fetch and check out |
| `source_path` | string | — | Yes | Destination checkout path |
| `update` | boolean | `true` | No | Fetch the revision from `origin` |
| `include_submodules` | boolean | `true` | No | Initialize submodules recursively |

## Example

```yaml
tasks:
  checkout-nico-source:
    repository: https://github.com/NVIDIA/infra-controller.git
    revision: 0123456789abcdef0123456789abcdef01234567
    source_path: /opt/nico/infra-controller
```

## Output

The result records the configured repository, absolute source path, and exact
checked-out commit.
