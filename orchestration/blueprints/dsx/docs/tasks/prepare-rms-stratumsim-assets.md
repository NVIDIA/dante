<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# prepare-rms-stratumsim-assets

## Overview

Stages a packaged RMS Helm chart from the Dante workspace onto the SSH target.
Optionally creates or updates owned image-pull Secrets for RMS and StratumSIM.
Run this task after Kubernetes is available and before deploying either add-on.

The task validates all local inputs before remote changes. A chart must be a
gzip-compressed tar package, at most 32 MiB compressed and 128 MiB expanded,
with one chart directory containing valid `Chart.yaml` metadata. Archive links,
special files, duplicate paths and path traversal are rejected. Files must stay
inside the workspace, including after resolving symlinks.

The chart travels over SSH stdin and is written through a temporary file with
mode `0600`, then atomically replaces the configured destination. Identical
content is retained. No chart extraction occurs during staging. Point
`deploy-rms.chart_path` at the same remote `.tgz` path.

## Registry credentials

Provide a private Docker config JSON file with inline `auths` when cluster nodes
need registry credentials. The file is limited to 1 MiB. Credential-helper-only
configuration is unsupported: helper programs on the runner cannot authenticate
Kubernetes image pulls. Only inline authentication entries are placed in the
Kubernetes Secrets.

The task checks every destination Secret before staging or modifying resources.
It refuses existing Secrets without its ownership labels. Matching owned
Secrets remain unchanged; changed owned credentials are reconciled. Existing
namespaces are retained. Registry credentials never appear in task results or
remote command arguments, and Kubernetes error output is withheld.

When `registry_config_file` is empty, the task stages only the chart and performs
no Secret or namespace operations. Public images, pre-pulled images and separately
managed pull Secrets remain usable. This task does not build or publish images.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip preparation. |
| `chart_archive` | string | — | Yes | Packaged Helm `.tgz` inside the workspace; relative paths resolve there. |
| `chart_path` | string | — | Yes | Clean absolute remote `.tgz` destination. |
| `registry_config_file` | string | — | No | Private Docker config JSON file inside the workspace. |
| `image_pull_secret` | string | `dante-simulator-registry` | No | Name of the owned `kubernetes.io/dockerconfigjson` Secret in each namespace. |
| `namespaces` | list of strings | `[stratumsim, rack-manager]` | No | Unique Kubernetes namespaces receiving the pull Secret. |
| `timeout_seconds` | integer | `300` | No | Overall remote operation timeout, from 1 to 3600 seconds. |

## Example

Package the authoritative RMS Helm chart with `helm package` and place the
result in the workspace as `rms-chart.tgz`. Stage registry credentials privately
as `registry-config.json` when needed. The target requires an SSH connection,
a working kubeconfig and `kubectl` for optional Secret reconciliation.

```yaml
tasks:
  prepare-rms-stratumsim-assets:
    chart_archive: rms-chart.tgz
    chart_path: /home/nico/nico/lab/.dante-rms/rack-manager.tgz
    registry_config_file: registry-config.json
  deploy-stratum-sim:
    image: registry.example.com/lab/stratumsim:v0.2.0-rc10
    dataset_file: equipment.yaml
    image_pull_secrets: [dante-simulator-registry]
  deploy-rms:
    namespace: rack-manager
    release: rack-manager
    chart_path: /home/nico/nico/lab/.dante-rms/rack-manager.tgz
    image_repository: registry.example.com/lab/rms-api
    image_tag: v0.8.0-rc4
    image_pull_secret: dante-simulator-registry
    insecure: true
    database_mode: memory

workflows:
  prepare-and-deploy-addons:
    - prepare-rms-stratumsim-assets
    - deploy-stratum-sim
    - deploy-rms
```

Use the normal workspace settings `global.block_on_exit: always` and
`global.visualizer.enabled: true`. Dry-run performs local archive and credential
validation, then records the plan without SSH, Kubernetes calls or credential
disclosure. It does not verify image availability or chart/runtime compatibility.

## Results and cleanup

| Field | Meaning |
| --- | --- |
| `chart_path` | Remote chart package destination. |
| `chart_sha256` | Fingerprint of the staged archive. |
| `secrets` | Namespace, name and `created`, `updated`, `reused` or `planned` action for each Secret. |
| `planned` | Whether this was a dry-run. |

Add-on destroy tasks preserve registry Secrets and the staged chart. Full lab
teardown may remove the chart with its enclosing lab directory and removes
Secrets when resetting the cluster. Place the remote chart under the dedicated
lab directory when using that full lifecycle.
