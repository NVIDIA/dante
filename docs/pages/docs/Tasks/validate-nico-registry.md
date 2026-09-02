<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Validate NICo Registry Task

## Overview

`validate-nico-registry` probes the OCI Distribution API and optionally
requires specific NICo image manifests. Registry probes are always direct and
bypass HTTP proxy environment variables. Failures report the exact registry
URL, HTTP status, and curl exit status without including response bodies.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `endpoint` | string | — | Yes | Registry `host:port` |
| `scheme` | string | `https` | No | `https` or explicit lab-only `http` |
| `images` | list of strings | Empty | No | Image repositories to verify |
| `tag` | string | — | When `images` is set | Immutable tag |

## Example

```yaml
tasks:
  validate-nico-registry:
    endpoint: nico-host-1:5000
    scheme: http
    images: [nico, nico-rest-api]
    tag: dev
```

## Output

The result records reachability and every verified image manifest.
