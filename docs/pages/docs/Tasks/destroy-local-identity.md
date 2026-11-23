<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# destroy-local-identity

## Overview

Removes what [deploy-local-identity](deploy-local-identity.md) runs on the
workflow's SSH target: the `dante-local-openbao` and `dante-local-keycloak`
containers, with the anonymous volumes their images declare (OpenBao's
`/openbao/file` and `/openbao/logs`). With `purge: true` it also deletes
`data_dir`, which holds the lab CA, the OpenBao data and init record, and the
Keycloak realm file.

Without `purge`, a later `deploy-local-identity` with the same `data_dir`
reuses the CA and the OpenBao data, so the KV entries, client secrets, PKI
mounts and auth mounts come back unchanged. Keycloak imports the realm again
with the same client secrets, but with a new signing key: tokens that it
signed before the teardown are no longer valid.

The task removes only containers that mount `data_dir`. A container with one
of these names that does not mount it belongs to another deployment: the task
stops with an error and leaves it in place. The task checks that each
container is gone after removal and deletes `data_dir` only after both are
gone. When a step fails it exits non-zero and keeps `data_dir`, so a rerun can
finish the teardown.

The task is idempotent: absent containers and an absent directory are not
errors, and a run on a clean host changes nothing.

## Requirements

- The workspace SSH connection, with passwordless `sudo` on the target.
- `docker` on the target.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip the teardown. |
| `data_dir` | string | `/var/lib/dante/local-identity` | No | The `data_dir` that `deploy-local-identity` used. It must be a clean absolute path at least two levels below `/`. |
| `purge` | boolean | `false` | No | Also delete `data_dir`. The task deletes only a directory that `deploy-local-identity` marked, or one with the init record of an earlier deployment. |

## Results

| Field | Description |
| --- | --- |
| `data_dir`, `purge` | The directory and the `purge` setting. With `purge: true` and `validation: removed`, the directory is gone. |
| `containers` | The two container names the task targets. The result does not record which ones were present. |
| `validation` | `removed`, or `dry-run`. |

## Example

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

tasks:
  destroy-local-identity:
    purge: true

workflows:
  destroy-local-identity:
    - destroy-local-identity
```

## Dry run

With `global.exec_mode: dry-run` the task validates `data_dir` and reports what
it would remove with `validation: dry-run`. It does not connect to the target.
