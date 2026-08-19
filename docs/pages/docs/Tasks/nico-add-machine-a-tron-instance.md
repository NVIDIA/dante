<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Add machine-a-tron instances to NICo

## Overview

`nico-add-machine-a-tron-instance` deploys machine-a-tron to an existing NICo
control plane by always invoking NICo's idempotent
`helm-prereqs/setup-machine-a-tron.sh`. The upstream installer owns the complete
lifecycle: namespace and pull-secret setup, CA and Vault refresh, BMC and UEFI
credential seeding, DPF simulation prerequisites, NICo Core proxy or network
configuration, DHCP and resource-pool sizing, database safety checks,
certificate reissue, Helm deployment, and bounded end-to-end verification.

Without `values_path`, `override` mode generates the installer's standard
standalone-host topology from `instances`, while `scale` mode uses the
installer's own `machine-a-tron-scale.yaml`. DANTE does not apply `instances`
to that pre-shaped scale topology. When `values_path` is set, DANTE passes the
absolute remote path to the same installer as `VALUES_FILE`. Scale and custom
values both set `MAT_MULTIPOD=1` so the selected file's `pods` map is preserved.
Supplying a values file never selects a direct Helm deployment.

The custom file is a base values file, not an authoritative replacement for
the installer. Effective chart configuration is applied in this order:

1. Chart defaults.
2. The file selected by `VALUES_FILE`.
3. The installer's generated site overlay.

The generated overlay always sets the machine-a-tron image repository and tag.
In `scale` mode it also pins the mock host and DPU passwords to the installer-
managed site credential. Within that Helm overlay, `MAT_MULTIPOD=1` suppresses
the installer's generated single-pod topology. The script also uses the flag
for controller-mode proxy behavior and per-group OOB DHCP sizing.

`values_path` must be an absolute path on the configured NICo SSH host, not a
path uploaded from or resolved against the machine running DANTE. Relative and
home-relative paths are rejected. Custom values require a NICo checkout whose
installer supports both `VALUES_FILE` and `MAT_MULTIPOD`. Scale mode requires
the `MAT_MULTIPOD` and `--scale` contracts. DANTE fails closed before invoking
the installer when a required capability is unavailable.

## Supported custom topology

The installer's lifecycle calculations model a fleet as a host count and one
DPU-per-host ratio. Custom files are therefore limited to homogeneous host
machine groups under `pods.<pod>.machines.<group>` where every active group has
a positive `hostCount` and the same `dpuPerHostCount`.

The custom-values contract does not support:

- rack-only topology under `pods.<pod>.racks`;
- heterogeneous groups with different DPU-per-host ratios, including mixed
  compute, switch, and power-shelf groups; or
- opaque topology supplied through `configFiles.matConfigs`.

The upstream script cannot derive accurate sizing and verification targets for
those shapes. Use only topologies that it can lifecycle-manage completely.

For a single active machine group, the installer can read `hostCount` and
`dpuPerHostCount` from the file. Multiple homogeneous groups may share one
override-mode pod, but multiple machine-a-tron pods require `scale` mode and
`mat-k8s-controller` so every BMC can be routed correctly. For multiple groups
or pods, set both `lifecycle_host_count` to the total host count and
`lifecycle_dpu_per_host` to the common ratio. The two settings must be supplied
together. Omitting them leaves installer-wide scalar resource-pool sizing and
the final verification target based on only the first group; the dedicated
multi-group OOB DHCP sizing check still walks every group.

Select a mode that matches the values file:

- `override` uses one shared BMC proxy and is appropriate only for an isolated
  simulation control plane.
- `scale` configures controller mode, removes the shared proxy, prepares the
  simulated networks and pools, and expects the values file to enable and
  configure `mat-k8s-controller`. With no custom file, the setup script selects
  its built-in scale values and derives lifecycle counts from that file.

Every scale deployment requires the `mat-k8s-controller` image selected by the
values file to be pullable on each target node. The upstream built-in scale
file falls back to the bare `mat-k8s-controller:0.1.0` subchart default, so that
exact image must be pullable from the default registry or preloaded. Otherwise,
use a custom scale file that pins `mat-k8s-controller.image.repository` and
`mat-k8s-controller.image.tag` (and an image pull Secret when required).
Task-level `image_registry` and `image_tag` configure the main machine-a-tron
image, not the controller image.

The task currently uses the setup script's scale-network defaults:
`10.96.64.0/18` with gateway `10.96.64.1` for OOB, and
`192.168.176.0/20` with gateway `192.168.176.1` for admin. A custom scale file's
relay addresses must match those gateways, and its OOB addresses must be inside
the cluster's Kubernetes ServiceCIDR so `mat-k8s-controller` can create the
per-BMC ClusterIP Services.

Keep any `global.namespaceOverride` aligned with the task's `namespace`.
Leave `createNamespace: false` because the installer creates the namespace
before invoking Helm in both modes.

!!! danger
    An installer-driven Helm upgrade changes simulator workloads and
    configuration, but it does not remove inventory registered by an earlier
    fleet. Change topology only against a clean simulation-only NICo inventory.
    Run `destroy-nico-machine-a-tron` or the corresponding upstream cleanup
    contract before replacing a fleet. Never replace simulator inventory on a
    shared or real-hardware control plane.

## Input resolution

Control-plane inputs are resolved from earlier task results first, then from
configuration:

1. NICo source path: `configure-nico`, `deploy-nico-prerequisites`, a NICo
   Core/REST/site-agent deployment result, `prepare-nico-lab-config`,
   `checkout-nico-source`, or `build-nico-images`; then `source_path`.
2. Remote kubeconfig: `deploy-nico-microk8s` or `deploy-nico-k3s`; then
   `kubeconfig_path` or `k8s.kubeconfig_path`.
3. Image registry and tag: explicit `image_registry` and `image_tag`
   overrides. When `values_path` is unset, the task otherwise uses the default
   `build-nico-images` result, provided `include_machine_a_tron` was not
   explicitly disabled. A custom values file instead supplies its own image
   coordinates when explicit task overrides are absent and DPF simulation is
   disabled. On a DPF-enabled site, set `image_registry`; the upstream script
   uses `NICO_IMAGE_REGISTRY` to derive its DPF simulator image as well.

Explicit registry, tag, and optional pull credentials are forwarded to the
installer for both generated and custom values. A custom file should normally
leave its top-level machine-a-tron `image.repository` and `image.tag` empty
when task-level image overrides are provided, so the installer overlay remains
the source of truth. When relying on the file instead, the current upstream
parser recognizes those image values only as double-quoted YAML scalars; use
explicit task-level `image_registry` and `image_tag` for other YAML forms.

When an input or required installer capability cannot be resolved, the task
exits before changing the cluster and reports the prerequisite task or exact
configuration key to set.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip the task. |
| `values_path` | string | — | No | Absolute path to a machine-a-tron base values YAML on the configured NICo SSH host. The upstream installer consumes it through `VALUES_FILE`. |
| `instances` | integer | `10` | No | Number of simulated standalone hosts for built-in `override` mode; must be greater than zero. Ignored with `values_path` or `scale` mode. |
| `mode` | string | `override` | No | Upstream installer mode: `override` for a shared BMC proxy or `scale` for controller mode. |
| `lifecycle_host_count` | integer | — | Multi-group custom topology | Total hosts used by installer sizing and verification. Must be set with `lifecycle_dpu_per_host`. |
| `lifecycle_dpu_per_host` | integer | — | Multi-group custom topology | Common DPU count per host used by installer sizing and verification. Must be set with `lifecycle_host_count`. |
| `source_path` | string | Earlier NICo task result | No | Remote unified `infra-controller` checkout containing `helm-prereqs/setup-machine-a-tron.sh`. |
| `kubeconfig_path` | string | Earlier cluster task result or `k8s.kubeconfig_path` | No | Kubeconfig path on the configured NICo SSH host. |
| `image_registry` | string | Earlier image-build result when `values_path` is unset, or `NICO_IMAGE_REGISTRY` | DPF-enabled custom values | Registry namespace forwarded to the installer; machine-a-tron is read from `<image_registry>/machine-a-tron`, and the upstream script also derives its DPF simulator image from this registry. |
| `image_tag` | string | Earlier image-build result when `values_path` is unset, or `MAT_IMAGE_TAG` | No | Machine-a-tron image tag forwarded to the installer. |
| `namespace` | string | `nico-mat` | No | Kubernetes namespace managed by the installer. Keep any `global.namespaceOverride` in the values file aligned with it. |
| `registry_pull_username` | string | `$oauthtoken` | No | Registry username used if the installer must create the image pull Secret. |
| `registry_pull_secret` | string | `REGISTRY_PULL_SECRET` | No | Secret registry password or API key used if the image pull Secret is absent. |
| `helm_qps` | integer | `15` | No | Kubernetes client queries per second forwarded to the installer as `HELM_QPS`; zero or omitted uses `15`, and negative values are rejected. |
| `helm_burst_limit` | integer | `30` | No | Kubernetes client burst limit forwarded to the installer as `HELM_BURST`; zero or omitted uses `30`, and negative values are rejected. |

## Custom base-values example

The following workspace deploys the supported
[`simple-hosts.yaml`](https://github.com/nvidia/dante/blob/main/docs/examples/dsx/machine-a-tron/simple-hosts.yaml)
example. The file must exist at the specified path on the configured SSH host.
The setup script prepares the external NICo state before installing the chart.

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

k8s:
  kubeconfig_path: /home/username1/.kube/config

ssh:
  ip_address: lab-host
  user: username1

tasks:
  nico-add-machine-a-tron-instance:
    source_path: /home/username1/nico/infra-controller
    values_path: /home/username1/dante/docs/examples/dsx/machine-a-tron/simple-hosts.yaml
    namespace: nico-mat
    mode: override
    lifecycle_host_count: 3
    lifecycle_dpu_per_host: 2
    image_registry: lab-host:5000/nico
    image_tag: acbfdb7f
    helm_qps: 15
    helm_burst_limit: 30

workflows:
  deploy-machine-a-tron:
    - nico-add-machine-a-tron-instance
```

The example references `machine-a-tron-pull` through
`global.imagePullSecrets`. The installer creates that Secret when it is absent
and `registry_pull_secret` is available. Update the example's relay addresses
to match the live NICo site networks before deployment.

The template disables UFM simulation. If enabled, one authentication Secret is
shared by the release, while each machine-a-tron pod exposes only its own UFM
inventory.

### Complex mixed-host example

The supported
[`mixed-hosts.yaml`](https://github.com/nvidia/dante/blob/main/docs/examples/dsx/machine-a-tron/mixed-hosts.yaml)
example approximates a larger mixed environment without using the rack,
switch, or power-shelf shapes that the installer cannot lifecycle-size with one
DPU ratio. It defines four host hardware types in one `mat-0` pod: 30 hosts
total, each with two DPUs. Keeping the topology in that one pod lets the setup
script own its rollout, certificate refresh, readiness wait, and diagnostics.

Use these task settings with that file:

```yaml
tasks:
  nico-add-machine-a-tron-instance:
    source_path: /home/username1/nico/infra-controller
    values_path: /home/username1/dante/docs/examples/dsx/machine-a-tron/mixed-hosts.yaml
    namespace: nico-mat
    mode: override
    lifecycle_host_count: 30
    lifecycle_dpu_per_host: 2
    image_registry: lab-host:5000/nico
    image_tag: acbfdb7f
    registry_pull_secret: REPLACE_ME
```

Before deployment, replace every relay address with the corresponding live site
gateway and confirm the site has the documented free capacity. Shared-proxy
mode redirects Site Explorer's Redfish traffic through the simulator, so this
example is only suitable for a clean, isolated simulation control plane.

## Generated topology using earlier NICo results

Omit `values_path` to use the installer's standard generated host topology:

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

tasks:
  build-nico-images:
    source_path: /home/username1/nico/infra-controller
    registry: lab-host:5000/nico
    tag: acbfdb7f
    target: images

  nico-add-machine-a-tron-instance:
    instances: 10
    mode: override

workflows:
  deploy-nico-with-machine-a-tron:
    - deploy-nico-microk8s
    - configure-nico
    - build-nico-images
    - deploy-nico-prerequisites
    - deploy-nico-core
    - nico-add-machine-a-tron-instance
```

`deploy-nico-rest` and `deploy-nico-site-agent` may remain in the broader NICo
workflow as needed. The setup script validates the NICo Core services it
requires.

The canonical `generate-nico-microk8s-workspace` skill includes this
task in its deploy and combined workflows. Its generated configuration uses
ten installer-generated instances in `nico-mat`, consumes the consolidated
image-build result, and precedes diagnostics and validation of that namespace.

## Pull machine-a-tron from NGC

Export the pull credential through the task's supported environment alias:

```bash
export REGISTRY_PULL_SECRET="${NGC_CLI_API_KEY}"
```

Then set the registry and tag on the task to override image-build results:

```yaml
tasks:
  nico-add-machine-a-tron-instance:
    instances: 10
    image_registry: nvcr.io/example/nico
    image_tag: 0838a985c3c4bcd2c38471ff85812f36882968ce
    registry_pull_username: $oauthtoken
```

## Output

The task result records generated override-topology instances (zero for a
custom file or built-in scale mode), mode, resolved source and kubeconfig
paths, optional base-values path, resolved task image registry and tag, Helm
release, and namespace. Registry credentials and installer-derived lifecycle
counts are never written to task results.

In `dry-run` mode, DANTE records the upstream installer action without
connecting to or changing the NICo cluster.

## Readiness boundary

The setup script performs bounded end-to-end verification after Helm
deployment. It waits for the client certificate, BMC interfaces, expected
inventory, exploration, and managed-machine creation according to its
lifecycle counts. It can finish after reporting partial convergence, allowing
ingestion to continue in the cluster. Task success is therefore not proof that
every simulated endpoint has reached its final NICo lifecycle state.

After the task completes, compare expected and managed NICo inventory with the
configured topology and inspect machine-a-tron logs. Controller-mode users
should additionally verify the per-BMC Services created by
`mat-k8s-controller`.
