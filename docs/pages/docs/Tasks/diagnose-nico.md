<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Diagnose NICo Task

## Overview

`diagnose-nico` performs read-only inspection over the configured SSH
connection. It streams host resource pressure, Docker and local-registry state,
MicroK8s and containerd state, Kubernetes API health, nodes, workloads,
networking, storage, events, Helm releases, pod descriptions, complete current
and previous container logs, and a live stdout/stderr follow window into the
DANTE report.

The task also records targeted diagnostics for PostgreSQL blockers, Temporal
connectivity, kube-proxy rules, Vault and External Secrets object names, and
cert-manager resources. Its structured deployment inventory records the exact
infra-controller revision, Kubernetes version, Helm releases and revisions,
container image IDs, and SHA-256 hashes of selected configuration files. It
does not print Kubernetes Secret contents, Helm values, configuration file
contents, environment variables, SSH credentials, or registry authentication.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip this task |
| `source_path` | string | `configure-nico` result | No | Unified checkout whose Git revision is captured |
| `config_paths` | list of strings | `configure-nico` values paths | No | Configuration files recorded by path and SHA-256 hash |
| `namespaces` | list of strings | `[]` | No | Namespaces for detailed resources, descriptions, and logs |
| `tail_lines` | integer | `-1` | No | Current and previous lines captured per container; `-1` captures all available lines |
| `follow_seconds` | integer | `15` | No | Seconds to follow live stdout and stderr from every current pod after the snapshot; `0` disables following |
| `registry_name` | string | `nico-registry` | No | Remote local registry container to inspect |

## Example

```yaml
tasks:
  diagnose-nico:
    run_when: always
    source_path: /home/username1/nico/infra-controller-fork-dante-lab
    namespaces:
      - postgres
      - vault
    tail_lines: 200
    follow_seconds: 0
    registry_name: nico-registry
```

## Output

Every captured line is streamed while the task runs and archived in
`engine/log.json` for the Visualizer. Current logs, logs from a previous
terminated container, and live-follow output are labeled separately.

The structured task result includes readiness counts for nodes, pods,
Deployments, StatefulSets, DaemonSets, Jobs, persistent volume claims, and Helm
releases, plus the MicroK8s state, registry presence, restart history, and
warning-event count. It also contains source and Kubernetes versions, Helm
release inventory, runtime image inventory, and configuration hashes.
`analyze-nico-run` writes these fields into `analysis/run-summary.json` and
uses them to populate the Visualizer Analysis tab. Configure `run_when: always`
so this evidence is retained after an earlier deployment task fails.
