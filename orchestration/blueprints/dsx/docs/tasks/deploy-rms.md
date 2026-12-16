<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# deploy-rms

## Overview

Builds a pinned RMS source revision or selects a versioned prebuilt image,
then installs or upgrades one DANTE-owned release using the authoritative
`nv-rms/helm` chart. Both image paths share the same Helm deployment, ownership
checks, values handling, and NICo attachment behavior. Configure chart values
directly under `tasks.deploy-rms.values` in `dante.yaml`, with an optional
remote `values_path` for site configuration.

The task validates the rendered chart before creating resources, records release
ownership in a ConfigMap, installs with Helm, and checks rollout plus TCP
connectivity to the RMS Service from the SSH target. The result reports
`validation: deployment-rollout-and-tcp`: this does not verify gRPC, certificates,
NICo configuration, or simulated hardware operations. Complete a separate
NICo-to-RMS-to-simulator check before treating rack management as ready.

`deploy-rms` is a standalone task, not a stage of
[deploy-nico](deploy-nico.md). It needs an existing Kubernetes cluster and a
chart on the SSH target. Source builds use the chart in the source checkout;
prebuilt images require `chart_path`. In a full lab workflow it runs after
`deploy-nico` (which creates the cluster), and after
[prepare-rms-stratumsim-assets](prepare-rms-stratumsim-assets.md) when staging
a chart archive and registry Secrets. Configure NICo Core to use it with
`deploy-nico.prepare-nico-lab-config.rms.api_url`, and keep
`NICO_SKIP_RMS: "true"` in `deploy-nico.deploy-nico-prerequisites.environment`
so NICo does not install its own RMS.

## Requirements and behavior

- Configure the workspace SSH connection. With an explicit kubeconfig, the
  remote target needs `helm` and `kubectl`. Without one, the task uses
  `microk8s helm3` and `microk8s kubectl`; enable Helm with
  `microk8s enable helm3`. The host must reach the Kubernetes API and Service
  network.
- Use a dedicated namespace. Existing namespaces are retained; unrelated RMS
  deployments or releases are rejected instead of adopted.
- Secure mode is the default and requires RMS API and switch certificate
  configuration in `values_path` or inline `values`. Certificates, registry
  Secrets, and an optional external database must already be available. Chart-managed
  certificates require the site's cert-manager installation and issuer.
- `database_mode: memory` is the disposable-lab default. `external` requires
  explicit database host, name, and credentials Secret in the site values.
  The task does not provision Postgres, run external-secret helpers, or patch
  a shared Postgres operator. Standalone chart Postgres is unsupported.
- Task overrides always select one replica, disable database deletion hooks,
  ServiceMonitor and Grafana resources, and enforce the requested image and
  namespace. Insecure mode also disables certificate mounts/issuance for the
  simulator switch connection.
- Helm renders the Deployment with a `Recreate` strategy and 330 seconds of
  termination grace before Kubernetes creates or updates it. The protections
  are part of the Helm release, including its first Pod, and do not require a
  second rollout after installation. RMS shutdown can wait up to five minutes
  for cooperative job cancellation. There is no public drain-all-jobs API.
  Quiesce callers and finish known jobs before upgrading; memory state and unfinished job tracking
  do not survive replacement.
- Failed installs retain ownership so a corrected rerun can reconcile them.
  Errors include a bounded pod-state summary without application logs or secret
  payloads. Dry-run validates local inputs and records an intended operation;
  it does not inspect the remote chart, image, or cluster.

## Image selection and chart values

When `global.image_registry.repository` or the task's `image_registry.repository`
is configured, source-backed deployment checks the `rms` image first. Its default
path is `rms-api`, and its tag is the pinned source commit's first 12 characters
(or `0.0.1` without a known version). Per-image settings under
`image_registry.images.rms` can override `repository`, `path`, and `tag`;
`image_registry.tag` overrides the common version. A cache hit is pulled, checked
for the build host platform, and deployed directly from the selected registry
with its immutable digest. Missing images are built and published to that
registry, then pulled and verified before deployment. An image that appears
during the build is retained and verified; it is not replaced by the local
build. Registry authentication, transport, and platform errors stop deployment
without a source-build fallback. This path does not enable or push to the local
MicroK8s registry. Configure `image_pull_secret` (or chart values) for an existing
Secret in the RMS namespace when the selected registry requires authentication. An absent
default Helm chart is still fetched from the pinned source checkout; use
`chart_path` for a separately staged chart. Explicit `image_repository` and
`image_tag` remain authoritative prebuilt-image inputs.

For a source build, set `revision` and an absolute `source_path` on the
SSH build host. The SSH user needs Git and Docker access without sudo,
plus noninteractive access to the repository. With no image registry configured,
the original local-registry path also requires MicroK8s access without sudo.
The Linux host also needs Bash,
GNU `timeout`, and `setsid` for bounded source execution. DANTE checks the
existing origin and clean working tree, fetches the revision, builds and publishes
the image, and pins the selected registry digest. With no `image_registry`
configuration, it retains the original `localhost:32000/rms-api` behavior. If `chart_path` is omitted,
Helm uses `<source_path>/helm` from that checkout. This default requires a
chart-bearing revision. For older source revisions, supply a separately staged,
compatible chart in `chart_path` and record its version alongside the source
pin. Validate the selected chart and image together. DANTE checks the chart
before starting the image build.

Source-cached chart versions can include SemVer build metadata such as
`+source.<digest>`. DANTE's Helm post-renderer converts `+` to `_` in the
`helm.sh/chart` resource and Pod labels so those versions remain valid in
Kubernetes. The chart package, version annotations, image digest, and selectors
are preserved.

Source checkout has a 35-minute deadline, including bounded cluster readiness
and Git operations. The build/publish stage has a five-hour deadline, with
individual limits of four hours for Docker build and 20 minutes for push.
Registry readiness probes also have connection and response timeouts.
`wait_timeout_seconds` controls the later Helm deployment; it does not shorten
these source-stage limits.

Source commands run in a supervised process group. Cancellation or loss of
the SSH control stream stops that group; a ten-second heartbeat timeout handles
a silent connection failure. Termination escalates to a forced kill after two
seconds. Operations completed before interruption are retained; there is no
rollback. DANTE does not proceed to image publication or Helm
installation after a source stage fails. Check the retained checkout and build
cache before retrying an interrupted build; no successful deployment is
reported for a canceled stage.

For an existing image, set `image_repository`, `image_tag`, and `chart_path`.
The image and chart must be compatible and support the target architecture.
Do not combine source-build inputs with a prebuilt image. If neither is
configured, the preceding `deploy-nico.build-nico-simulator-images` result may
supply the image; it still needs a chart path. Explicit inputs take precedence
over that fallback.

Helm values are applied in this order, with later layers taking precedence:

1. The chart defaults.
2. The remote `values_path` file, when configured.
3. The nested `values` map from `dante.yaml`.
4. DANTE's managed fields for image selection, namespace, transport,
   persistence, one replica, and safe lifecycle behavior.

Use nested YAML keys in `values`, following your selected chart's schema.
For example, `apiServer.logLevel` and `apiServer.maxTrackedJobs` configure the
server, while `commonLabels` adds chart-supported resource labels.
Protected fields cannot enable database deletion hooks, shared database
helpers, additional replicas, or a different image. Use the corresponding task
parameters to select the managed image, transport, and database mode. Rendered
resources are validated before installation. Helm post-rendering applies the
managed Deployment lifecycle fields to both preflight output and the release
manifest, using the target's existing `kubectl` (or `microk8s kubectl`).

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `image_registry.repository` | string | Inherits global repository | No | Shared registry base for reusable DSX images. |
| `image_registry.tag` | string | Source version, then `0.0.1` | No | Optional common image tag. |
| `image_registry.images` | map | Inherits global overrides | No | Per-image `repository`, `path`, and `tag` overrides. |
| `skip` | boolean | `false` | No | Skip deployment. |
| `repository` | string | `https://github.com/dsx-ai-factory/nv-rms.git` | Source build | RMS Git repository. |
| `revision` | string | — | Source build | Git ref to fetch; pin an immutable commit for reproducibility. |
| `source_path` | string | — | Source build | Absolute clean checkout path on the MicroK8s host. |
| `chart_path` | string | `<source_path>/helm` for source builds | Prebuilt image | Absolute remote path to the authoritative chart directory or packaged `.tgz`. |
| `values_path` | string | — | No | Absolute remote Helm values file. |
| `values` | map | `{}` | No | Inline Helm values; override the site file while retaining DANTE-managed fields. |
| `image_repository` | string | — | Prebuilt image | Container repository without scheme or tag. May come from the simulator image build result. |
| `image_tag` | string | — | Prebuilt image | Versioned image tag; moving aliases such as `latest` and `main` are rejected. |
| `namespace` | string | `rms` | No | Dedicated RMS namespace. |
| `release` | string | `rms` | No | DANTE-owned Helm release name, at most 53 characters. |
| `database_mode` | string | `memory` | No | `memory` or `external`. |
| `insecure` | boolean | `false` | No | Enable a plaintext RMS API for the lab. Outbound switch transport also uses plaintext unless `switch_mtls` is enabled. |
| `switch_mtls` | boolean | `false` | No | Keep outbound switch mTLS enabled with a plaintext RMS API. Set `apiServer.dnsDomain`, `defaultSwitchDomain`, `switchCertCertificates`, and `clientTlsCertificates` under `values.apiServer` or in `values_path`. Reference separate switch server and RMS client Secrets in the RMS namespace. With a secure API, switch mTLS is already enabled. |
| `image_pull_secret` | string | — | No | Existing registry Secret in the RMS namespace; site values may also supply pull Secrets. |
| `wait_timeout_seconds` | integer | `600` | No | Overall Helm, rollout and TCP readiness deadline, 1–3600 seconds. TCP connection attempts each allow five seconds, leaving time for an SSH transport reconnect within this deadline. |

## Source-build example

The source build and RMS test workflow is in
[`dante-deploy-rms-microk8s.yaml`](https://github.com/NVIDIA/dante/blob/dev/docs/examples/dsx/dante-deploy-rms-microk8s.yaml).
It retains source/image provenance for `deploy-rms-tests` and `validate-rms`
while the standalone RMS installation uses Helm. The test Job starts fresh RMS
processes; it does not exercise NICo's deployed RMS connection. See
[RMS tests on MicroK8s](https://github.com/NVIDIA/dante/blob/dev/docs/examples/dsx/RMS_MICROK8S.md)
for prerequisites and validation limits.

```yaml
tasks:
  deploy-rms:
    repository: https://github.com/dsx-ai-factory/nv-rms.git
    revision: 9a8549cfb32297bbcfe2ade7a5bed5d9396acbdb
    source_path: /home/laboperator/dante-nv-rms
    # Select a compatible, pinned chart staged separately on the target.
    chart_path: /home/laboperator/nv-rms-chart/helm
    namespace: rms
    release: rms
    insecure: true
    database_mode: memory
    values:
      apiServer:
        logLevel: debug
        maxTrackedJobs: 20000
```

## NICo attachment example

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
  deploy-rms:
    namespace: rack-manager
    release: rack-manager
    chart_path: /opt/nv-rms/helm
    image_repository: registry.example.com/lab/rms-api
    image_tag: v0.8.0-rc4
    insecure: true
    database_mode: memory
    values:
      apiServer:
        logLevel: debug
        maxTrackedJobs: 20000

workflows:
  deploy-rms-release:
    - deploy-rms
```

In a full lab, place it after `deploy-nico` and the chart staging task:

```yaml
workflows:
  deploy-nico-with-rms:
    - deploy-nico
    - prepare-rms-stratumsim-assets
    - deploy-stratum-sim
    - deploy-rms
```

Configure the Core before its deployment:

```yaml
tasks:
  deploy-nico:
    prepare-nico-lab-config:
      rms:
        api_url: http://rms-api-server.rack-manager.svc.cluster.local:8801
        enforce_tls: false
    deploy-nico-prerequisites:
      environment:
        NICO_SKIP_RMS: "true"
```

For a dedicated simulator Core, `deploy-devlab` can consume the
preceding `deploy-rms` endpoint automatically. The fleet connector consumes the
namespace/release result and checks Helm ownership before attaching BMC routing.

For secure external Postgres, set `insecure: false`, `database_mode: external`,
and supply the required TLS and database configuration through `values` or
`values_path: /opt/lab/rms-site-values.yaml`. Replace chart placeholders with
real site settings and reference Kubernetes Secrets for credentials.

## Results

| Field | Meaning |
| --- | --- |
| `executed` | Whether the deployment operation ran. |
| `repository`, `revision`, `source_path` | Source-build provenance; the revision is resolved to a commit. |
| `namespace`, `release` | Managed Helm release identity. |
| `chart_path` | Remote chart directory or package used for deployment. |
| `endpoint` | In-cluster RMS URL on port 8801, using the selected transport. |
| `image` | Selected image; source builds include an immutable registry digest. |
| `database_mode` | Selected persistence mode. |
| `validation` | `deployment-rollout-and-tcp` or `dry-run`; never a full rack-readiness claim. |

For removal, use [destroy-rms](destroy-rms.md).

## Migration

Replace the removed `deploy-nico-rms` and `destroy-nico-rms` task names with
`deploy-rms` and `destroy-rms` in task blocks and workflow lists. Keep explicit
`namespace` and `release` values to retain the existing Helm identity; the
canonical defaults are `rms`. Existing DANTE-owned Helm releases and ownership
markers remain compatible. Remove the old destroy task's `confirm` field;
release ownership and detached-caller checks remain enforced.

Earlier source-build `deploy-rms` versions created raw Kubernetes manifests.
Their `deployment_name` configuration is replaced by `release`; the chart's
Service is `rms-api-server`, so update callers to
`http://rms-api-server.<namespace>.svc.cluster.local:8801` for insecure labs.
DANTE does not adopt those old manifests or remove them automatically. Stop
callers, finish known jobs, verify the old resource identity, and remove only
that deployment's resources on the MicroK8s host before switching:

```bash
microk8s kubectl -n rms delete deployment/rms service/rms configmap/rms \
  --ignore-not-found --wait=true --timeout=600s
```

Use the old namespace and deployment name. The namespace, source checkout,
and images remain, but in-memory RMS state is lost. Then run the canonical
Helm deployment and verify a client operation against the new endpoint.
