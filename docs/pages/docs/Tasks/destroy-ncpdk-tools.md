<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# destroy-ncpdk-tools

## Overview

Removes what [install-ncpdk-tools](install-ncpdk-tools.md) made on the
workflow's SSH target, and only that. `install-ncpdk-tools` records what it
makes in `dir/.dante-ncpdk-tools.json`, each entry before the thing it names
exists. This task reads and checks the whole record first, and keeps a record
that it cannot read or that names something the install does not make. Then
it removes, in this order:

1. Each `/usr/local/bin` link that the record names, while the link still
   points into `dir/tools/<name>`. A link that points elsewhere now belongs
   to the host and stays.
2. Each folder that the record names, directly under `dir`: the NCPDK
   checkout with the collection's environment, the deployctl build, the
   artifact catalog files and the host tools.
3. The record, and `dir` itself when nothing else is left in it.

The task checks each removal. On the first failure it stops with an error and
keeps the record, so a rerun retries. Without a record it changes nothing and
reports `state: absent`, so a second run is a no-op.

Other content of `dir` stays, such as the site repository and the site
configuration of [render-ncpdk-site](render-ncpdk-site.md) and
[deploy-ncpdk](deploy-ncpdk.md); [destroy-ncpdk-site](destroy-ncpdk-site.md)
removes those with `purge`. The materializer image in Docker stays, like the
images that `destroy-nvke-csc` keeps. Run this task after `destroy-ncpdk-site`. The
downloads that `uv` and Go keep in the SSH user's caches also stay.

## Requirements

- The workspace SSH connection, with passwordless `sudo` on the target.
- `python3` on the target.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip the teardown. |
| `dir` | string | `/var/lib/dante/ncpdk` | No | `install-ncpdk-tools`' `dir`, at least two levels below `/`. |

## Results

| Field | Description |
| --- | --- |
| `dir`, `record` | The install dir and its record. |
| `state` | `removed`, or `absent` when `dir` has no record. |
| `removed` | The links and folders that the task removed. |
| `validation` | `removed`, `absent`, or `dry-run`. |

## Example

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

tasks:
  destroy-ncpdk-tools:
    dir: /var/lib/dante/ncpdk

workflows:
  destroy-ncpdk-tools:
    - destroy-ncpdk-tools
```

## Dry run

With `global.exec_mode: dry-run` the task validates `dir` and reports the
record's path with `validation: dry-run`. It does not connect to the target.
