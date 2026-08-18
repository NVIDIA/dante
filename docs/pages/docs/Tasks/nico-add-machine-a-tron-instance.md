<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Add machine-a-tron instances to NICo

## Overview

`nico-add-machine-a-tron-instance` adds a fleet of simulated bare-metal hosts
to an existing NICo control plane. It invokes NICo's idempotent
`helm-prereqs/setup-machine-a-tron.sh` through DANTE's internal NICo client, so
the upstream workflow remains responsible for namespace and secret setup,
CA/Vault refresh, BMC credential seeding, `bmc_proxy` configuration, DHCP pool
sizing, certificate refresh, Helm deployment, and bounded verification.

The task treats each configured instance as one simulated host. The upstream
machine-a-tron values determine the number of DPUs attached to each host.

## Input resolution

Control-plane inputs are resolved from earlier task results first, then from
configuration:

1. NICo source path: `configure-nico`, `deploy-nico-prerequisites`, a NICo
   Core/REST/site-agent deployment result, `prepare-nico-lab-config`,
   `checkout-nico-source`, or `build-nico-images`; then `source_path`.
2. Remote kubeconfig: `deploy-nico-microk8s` or `deploy-nico-k3s`; then
   `kubeconfig_path` or `k8s.kubeconfig_path`.
3. Image registry and tag: explicit `image_registry`/`image_tag` overrides;
   otherwise the default `build-nico-images` result, provided
   `include_machine_a_tron` was not explicitly disabled.

When an input cannot be resolved, the task exits before changing the cluster
and reports the prerequisite task or exact configuration key to set.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip the task. |
| `instances` | integer | `10` | No | Number of simulated host instances to add; must be greater than zero. |
| `source_path` | string | Earlier NICo task result | No | Remote unified `infra-controller` checkout containing `helm-prereqs/setup-machine-a-tron.sh`. |
| `kubeconfig_path` | string | Earlier cluster task result or `k8s.kubeconfig_path` | No | Kubeconfig path on the configured NICo SSH host. |
| `image_registry` | string | Earlier image-build result or `NICO_IMAGE_REGISTRY` | No | Explicit registry namespace override; machine-a-tron is read from `<image_registry>/machine-a-tron`. Use an NGC repository to pull a prebuilt image instead of the local build result. |
| `image_tag` | string | Earlier image-build result or `MAT_IMAGE_TAG` | No | Explicit machine-a-tron image tag override. |
| `namespace` | string | `nico-mat` | No | Kubernetes namespace for machine-a-tron. |
| `registry_pull_username` | string | `$oauthtoken` | No | Registry username used only if the image pull secret must be created. |
| `registry_pull_secret` | string | `REGISTRY_PULL_SECRET` | No | Secret registry password or API key used only if the image pull secret is absent. |

## Example using earlier NICo results

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

tasks:
  build-nico-images:
    source_path: /home/devtech1/nico/infra-controller
    registry: lab-host:5000/nico
    tag: acbfdb7f
    target: images

  nico-add-machine-a-tron-instance:
    instances: 10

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
workflow as needed; machine-a-tron itself requires the NICo Core services
validated by the upstream setup script.

The canonical `generate-nico-microk8s-spark-workspace` skill includes this
task in its deploy and combined workflows. It runs after `deploy-nico-site-agent`
with ten instances in `nico-mat`, consumes the consolidated image-build result,
and precedes diagnostics and validation of that namespace.

## Pull machine-a-tron from NGC

Export the pull credential through the task's supported environment alias:

```bash
export REGISTRY_PULL_SECRET="${DEVTECH_NGC_CLI_API_KEY}"
```

Then set the registry and tag on this task to override image-build results:

```yaml
tasks:
  nico-add-machine-a-tron-instance:
    instances: 10
    image_registry: nvcr.io/example/devtech-core
    image_tag: 0838a985c3c4bcd2c38471ff85812f36882968ce
    registry_pull_username: $oauthtoken
```

## Standalone example with configuration fallbacks

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

k8s:
  kubeconfig_path: /home/devtech1/.kube/config

ssh:
  ip_address: lab-host
  user: devtech1

tasks:
  nico-add-machine-a-tron-instance:
    instances: 25
    source_path: /home/devtech1/nico/infra-controller-dante-lab
    image_registry: lab-host:5000/nico
    image_tag: acbfdb7f-amd64
    namespace: nico-mat

workflows:
  add-machine-a-tron:
    - nico-add-machine-a-tron-instance
```

## Output

The task result records the requested instance count, resolved source and
kubeconfig paths, image registry and tag, Helm release, and namespace. Registry
credentials are never written to task results.

In `dry-run` mode, DANTE records the SSH script action without connecting to or
changing the NICo cluster.
