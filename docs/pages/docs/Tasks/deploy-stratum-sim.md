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
By default it also loads and starts one `dgx-h100` simulator and exposes its
HTTPS Redfish listener at TCP 10000 for the NICo integration task. A small
sidecar built from the matching immutable NICo runtime image normalizes a
trailing slash on Redfish collection paths before forwarding to StratumSIM;
this covers NICo clients that request `/Managers/` while the simulator serves
its advertised `/Managers` resource. The same compatibility sidecar normalizes
the `dgx-h100` service-root vendor from `ami` to `AMI`, matching NICo's
case-sensitive DGX platform detection, and supplies the current Redfish
Manager `DateTime` required by NICo's pre-ingestion time-sync check. For
simulator writes, it also removes `If-Match` before forwarding because this
StratumSIM release compares the supplied pre-write ETag with the post-write
representation and otherwise rejects NICo's valid BIOS update with HTTP 412.
The sidecar also maps NICo's legacy DGX lockdown path `/Bios/SD` to
StratumSIM's Redfish `/Bios/Settings` representation. Because the simulator's
support-only `dgx-h100` profile rejects state-changing BIOS and Host Interface
requests, the sidecar acknowledges only NICo's lockdown PATCHes and reports
their locked AMI state through the corresponding BIOS and Host Interface
reads. NICo still initiates and verifies the operation; no NICo persistence is
bypassed. These compatibility changes are confined to the dedicated lab
sidecar. Configuration loading and simulator startup are reconciled until
Redfish is live, so a Service endpoint transition during a Deployment rollout
cannot leave the replacement pod unconfigured.

The locked representation supplies both AMI (`KCSACP`, `USB000`, disabled Host
Interface) and Viking (`KcsInterfaceDisable`, `RedfishEnable`) fields because
NICo's two Redfish readers classify this DGX profile differently.

A second, non-root pod-local adapter corrects the unmodified simulator's BMC
identity projection after host DHCP. For BMC Ethernet-interface GETs it preserves
upstream authentication failures, then reads the exact native `dante-bmc` static
lease instead of the host lease. Missing or invalid native BMC state produces
HTTP 503; the initial empty network catalog passes the Redfish-only profile
through. Port 10002 is reserved on pod loopback and is not exposed by the
Service. No StratumSIM source patch is required; native DHCP/PXE stays unchanged.

The sidecar exposes the simulated host NIC and its HTTP boot option, including
the `Boot.BootOptions` collection link and `Boot.BootOrder` on the System
resource that NICo reads when verifying boot order.
Trailing-slash requests are routed through the same compatibility handlers,
so `/Systems/DGX/` and `/Systems/DGX` expose the same boot configuration.
The boot-options collection includes expanded member data for NICo's AMI
client, as well as links to the individual boot-option resource.
The System serial is normalized to the same deterministic short serial used
by NICo's Expected Machine registration; the upstream simulator serial remains
available through the control API and in DANTE's integration result.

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
| `redfish_enabled` | boolean | `true` | No | Load and start the DANTE-owned NICo Redfish fixture. |
| `redfish_port` | integer | `10000` | No | In-cluster HTTPS Redfish Service port. |
| `redfish_proxy_image` | string | — | Yes when Redfish is enabled | Immutable matching NICo runtime image containing `nginx`, `openssl`, and `python3`; used only for Redfish compatibility and native BMC identity projection. |
| `redfish_label` | string | `nico-dgx-h100` | No | Stable simulator label used for identity observation. |
| `redfish_type` | string | `dgx-h100` | No | NICo-facing StratumSIM equipment type. |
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
| `redfish_endpoint` | Stable in-cluster HTTPS Redfish endpoint. |
| `redfish_label` | Simulator label containing the NICo-facing identity. |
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
    redfish_proxy_image: spark-devtech2:5000/nico/nico-runtime-container:0123456789abcdef0123456789abcdef01234567-arm64
    registry_insecure: true
    remote_forward_port: 18089

workflows:
  deploy-stratum-sim-only:
    - deploy-stratum-sim
```

The Service exposes TCP 8088, UDP 8089, and—when enabled—the single
NICo-facing Redfish listener on TCP 10000. Additional simulated device
protocols still need deterministic ports and explicit Kubernetes Services.
