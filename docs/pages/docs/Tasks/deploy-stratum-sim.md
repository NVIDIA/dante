<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# deploy-stratum-sim

Deploys one StratumSIM instance from an image already stored in the target
Spark registry. The task creates a DANTE-owned namespace, ConfigMap,
single-replica Deployment, and ClusterIP Service in MicroK8s. NICo components
use `http://stratumsim.stratumsim.svc.cluster.local:8088` by default.

The task starts a supervised Spark-loopback `microk8s kubectl port-forward` to
the Service, then uses DANTE's managed SSH-forward client to retain a private
operator-side listener. It verifies `/api/v1/health` through that exact path and
publishes `StratumSIM API` in the Visualizer Links tab. It never starts an
unmanaged `ssh -L` process or exposes the Spark API directly on the workstation.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---:|:---:|---|
| `skip` | boolean | `false` | No | Skip deployment when `true`. |
| `image` | string | — | Yes | Existing target-registry image with an immutable tag or digest. |
| `namespace` | string | `stratumsim` | No | Dedicated DANTE-owned Kubernetes namespace. |
| `name` | string | `stratumsim` | No | Deployment and Service name. |
| `api_host` | string | `0.0.0.0` | No | API bind address inside the pod; other values are rejected. |
| `api_port` | integer | `8088` | No | Control API Service port. |
| `webtransport_port` | integer | `8089` | No | WebTransport UDP Service port. |
| `database_mode` | string | `memory` | No | Database mode for the single shared instance. |
| `run_as_user` | integer | `10001` | No | Non-root container UID. |
| `registry_insecure` | boolean | `true` | No | Use HTTP for the Spark registry manifest preflight. |
| `remote_forward_port` | integer | `18089` | No | Spark-loopback port forwarded to the ClusterIP Service. |
| `wait_timeout_seconds` | integer | `300` | No | Deployment rollout timeout. |

## Results

| Field | Description |
|---|---|
| `namespace` | StratumSIM namespace. |
| `name` | Deployment name. |
| `service` | ClusterIP Service name. |
| `image` | Deployed registry image. |
| `in_cluster_endpoint` | Stable endpoint used by NICo pods. |
| `private_endpoint` | DANTE-local managed SSH-forward endpoint. |
| `url` | Browser-facing Visualizer Swagger URL. |

## Example

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888
    stratumsim_proxy:
      enabled: true
      path: /proxy/stratumsim/
      local_host: 127.0.0.1
      local_port: 18089

tasks:
  deploy-stratum-sim:
    image: spark-devtech2:5000/dante/stratumsim:v0.2.0-rc10-arm64
    registry_insecure: true
    remote_forward_port: 18089

workflows:
  deploy-stratum-sim-only:
    - deploy-stratum-sim
```

The Service exposes only TCP 8088 and UDP 8089. Additional simulated device
protocols need deterministic ports and explicit Kubernetes Services.
