<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# deploy-nico-rms

## Overview

Installs or upgrades one DANTE-owned RMS release using the authoritative
`nv-rms/helm` chart already present on the SSH target. The task does not copy a
chart into Dante or build/publish RMS images. Provide the chart checkout and an
explicit image version accessible to the cluster.

The task validates the rendered chart before creating resources, records release
ownership in a ConfigMap, installs with Helm, and checks rollout plus TCP
connectivity to the RMS Service from the SSH target. The result reports
`validation: deployment-rollout-and-tcp`: this does not verify gRPC, certificates,
NICo configuration, or simulated hardware operations. Complete a separate
NICo-to-RMS-to-simulator check before treating rack management as ready.

`deploy-nico-rms` is a standalone task, not a stage of
[deploy-nico](deploy-nico.md). It needs an existing Kubernetes cluster and a
chart already on the SSH target, so in a full lab workflow it runs after
`deploy-nico` (which creates the cluster) and after
[prepare-rms-stratumsim-assets](prepare-rms-stratumsim-assets.md) (which stages
the chart). Configure NICo Core to use it with
`deploy-nico.prepare-nico-lab-config.rms.api_url`, and keep
`NICO_SKIP_RMS: "true"` in `deploy-nico.deploy-nico-prerequisites.environment`
so NICo does not install its own RMS. It is unrelated to
[deploy-rms](deploy-rms.md), which builds and deploys RMS from source.

## Requirements and behavior

- Configure the workspace SSH connection and kubeconfig. The remote target needs
  `helm`, `kubectl`, and access to the Kubernetes API and Service network.
- Use a dedicated namespace. Existing namespaces are retained; unrelated RMS
  deployments or releases are rejected instead of adopted.
- Secure mode is the default and requires a site values file containing RMS API
  and switch certificate configuration. Certificates, registry Secrets, and an
  optional external database must already be available. Chart-managed
  certificates require the site's cert-manager installation and issuer.
- `database_mode: memory` is the disposable-lab default. `external` requires
  explicit database host, name, and credentials Secret in the site values.
  The task does not provision Postgres, run external-secret helpers, or patch
  a shared Postgres operator. Standalone chart Postgres is unsupported.
- Task overrides always select one replica, disable database deletion hooks,
  ServiceMonitor and Grafana resources, and enforce the requested image and
  namespace. Insecure mode also disables certificate mounts/issuance for the
  simulator switch connection.
- The task applies a `Recreate` deployment strategy and at least 330 seconds of
  termination grace. RMS shutdown can wait up to five minutes for cooperative
  job cancellation. There is no public drain-all-jobs API. Quiesce callers and
  finish known jobs before upgrading; memory state and unfinished job tracking
  do not survive replacement.
- Failed installs retain ownership so a corrected rerun can reconcile them.
  Errors include a bounded pod-state summary without application logs or secret
  payloads. Dry-run validates local inputs and records an intended operation;
  it does not inspect the remote chart, image, or cluster.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip deployment. |
| `chart_path` | string | — | Yes | Absolute remote directory containing the authoritative RMS chart. |
| `values_path` | string | — | Conditional | Absolute remote site values file; required for secure mode or external Postgres. |
| `image_repository` | string | — | Yes | Container repository without scheme or tag. |
| `image_tag` | string | — | Yes | Explicit versioned image tag; moving aliases such as `latest` and `main` are rejected. |
| `namespace` | string | `rack-manager` | No | Dedicated RMS namespace. |
| `release` | string | `rack-manager` | No | DANTE-owned release name, at most 53 characters. |
| `database_mode` | string | `memory` | No | `memory` or `external`. |
| `insecure` | boolean | `false` | No | Explicit disposable-lab opt-in: plaintext RMS API and insecure outbound switch transport. |
| `image_pull_secret` | string | — | No | Existing registry Secret in the RMS namespace; site values may also supply pull Secrets. |
| `wait_timeout_seconds` | integer | `600` | No | Overall operation deadline, 1–3600 seconds. |

## Example

Add this to a workspace whose SSH connection, kubeconfig, registry and chart
checkout have been prepared. Replace the paths and image with available lab
artifacts. Keep runtime defaults in the workspace YAML.

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

tasks:
  deploy-nico-rms:
    chart_path: /opt/nv-rms/helm
    image_repository: registry.example.com/lab/rms-api
    image_tag: v0.8.0-rc4
    insecure: true
    database_mode: memory

workflows:
  deploy-rms-release:
    - deploy-nico-rms
```

In a full lab, place it after `deploy-nico` and the chart staging task:

```yaml
workflows:
  deploy-nico-with-rms:
    - deploy-nico
    - prepare-rms-stratumsim-assets
    - deploy-stratum-sim
    - deploy-nico-rms
```

For secure external Postgres, set `insecure: false`, `database_mode: external`
and `values_path: /opt/lab/rms-site-values.yaml`. The site file must replace the
chart's database placeholders and supply its TLS materials. Avoid embedding
credentials in workflow YAML; reference Kubernetes Secrets.

## Results

| Field | Meaning |
| --- | --- |
| `namespace`, `release` | Managed Helm release identity. |
| `endpoint` | In-cluster RMS URL on port 8801, using the selected transport. |
| `image` | Requested repository and tag. |
| `database_mode` | Selected persistence mode. |
| `validation` | `deployment-rollout-and-tcp` or `dry-run`; never a full rack-readiness claim. |

For removal, use [destroy-nico-rms](destroy-nico-rms.md).
