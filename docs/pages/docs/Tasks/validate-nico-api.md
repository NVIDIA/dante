<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Validate NICo API Task

## Overview

`validate-nico-api` measures a configured NICo readiness or API request. It
does not assume an endpoint path that may change upstream.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `url` | string | — | Yes | Complete readiness or API URL |
| `expected_status` | integer | `200` | No | Required HTTP status |
| `timeout_seconds` | integer | `15` | No | Request timeout |
| `insecure_skip_verify` | boolean | `false` | No | Accept a lab self-signed certificate |

## Example

```yaml
tasks:
  validate-nico-api:
    url: https://nico.example.test/health
    expected_status: 200
```

## Output

The result records the URL, status, and request duration in milliseconds.
