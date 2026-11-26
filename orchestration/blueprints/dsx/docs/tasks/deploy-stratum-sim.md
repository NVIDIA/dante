<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deploy StratumSIM Task

## Overview

`deploy-stratum-sim` installs one StratumSIM development runtime in the existing
Kubernetes cluster reached through the workflow's SSH host. It loads a local
equipment dataset, starts the selected racks, reads the running simulator's
actual listener ports, and by default creates a stable ClusterIP Service for each device
management interface. Set `endpoint_mode: pod-ports` for large inventory labs that cannot
allocate one Service IP per management interface. It is independently usable alongside NICo and RMS.

The deployment has one replica, a `Recreate` strategy, resource requests and
limits, and API startup, readiness, and liveness probes. Runtime environment
settings and the resulting endpoint inventory are stored in two ConfigMaps.
An ephemeral volume at `/app/traces`, writable through filesystem group 65532,
lets the non-root runtime seed its synthetic workload traces during startup.
Dataset contents, which may include device credentials, are sent through the
private SSH HTTP connection and are not stored in ConfigMaps or task results.

### Runtime contract

Supply an image built for the target node architecture and verified to expose
the **equipment API** used by the earlier StratumSIM integration, including:

- `GET /api/v1/health`
- `GET /api/v1/deployments/current`
- `POST /api/v1/config/load`
- `GET /api/v1/simulators`
- `POST /api/v1/simulators/{label}/start`
- `GET /api/v1/simulators/{label}` (including its `connections` list)

The image must accept `--db-mode memory` and the `SIMULATOR_API_PORT` environment
variable. There is no default image: a version or digest does not itself prove
API or hardware-profile compatibility. Newer builds that expose only a Capsule
API require a separate adapter and fail this task's equipment API checks.
The earlier Dante example used `v0.2.0-rc10`; that reference is a contract clue,
not a qualification of any currently available image.

Dataset files must be regular YAML or JSON files of at most 32 MiB inside the
workspace, with unique equipment labels and unambiguous listener ports.
Legacy `direct` and native `port_map` protocol modes are supported.
Multiplexed or header-routed endpoints are unsupported. Listeners must
bind to pod-reachable addresses, normally `0.0.0.0`, and avoid the reserved
API/WebTransport ports 8088 and 8089. All dataset inventory is loaded; only the
selected enabled equipment listeners are started.

### Endpoint mapping

| Observed runtime protocol | Service interface | Published port | Target |
|---|---|---|---|
| Redfish | Device BMC | 443/TCP | Observed Redfish listener |
| NVUE | Switch NVOS | 443/TCP | Observed NVUE listener |
| SSH/SFTP | Switch NVOS | 22/TCP | Observed SSH listener |
| NMX-C | Switch NVOS | 9370/TCP | Observed NMX-C listener |
| gNMI | Switch NVOS | 9339/TCP | Observed gNMI listener, when present |
| `redfish_serial_format` | `legacy` | `legacy` (default) or `compact32`. Requires Stratum support; choose before enrollment and verify observed serials. |

BMC and NVOS receive separate, Kubernetes-allocated IP addresses. The task
preserves existing Service IPs on repeated deployment and verifies TCP
reachability from the SSH host. Services are internal to the cluster; NICo and
RMS must be able to reach its Service network. Other protocols are reported in
`unsupported_protocols` without a fabricated endpoint.

In `pod-ports` mode, endpoints use the current ready Pod IP and the observed
native listener ports. Only the API Service is created. Device `service` and
`dns_name` fields are empty. Rerun after Pod replacement to refresh addresses;
consumers must refresh their saved endpoints too. This mode does not provide
stable per-device IPs or NICo DHCP discovery. It is suitable for explicit-port
RMS calls and expected-inventory preparation. Switching away from existing
per-device Services requires an explicit simulator reset or a separate instance.

### Lifecycle and integration boundary

Repeated deployment reuses the same dataset and rack selection. It refuses
foreign resources, inconsistent ownership, a different dataset, a different
rack selection, or stale device Services. Choose another instance name or
explicitly destroy the old instance before changing its dataset or selection.
Shared namespaces are neither adopted nor relabeled.

The runtime uses memory storage. **After a pod replacement or restart, rerun
`deploy-stratum-sim`** to reload the dataset, start listeners, and refresh their
Service targets. The Service IPs survive pod replacement. API readiness alone
does not mean equipment has been restored; no background reconciliation
controller or automatic dataset recovery is installed.

This task supplies deployment and routing. It does not enroll racks in NICo,
create DHCP leases, configure NICo's RMS backend, run PXE/host callbacks, or
prove firmware, power, fabric, or certificate workflows. Direct listeners can
still need profile-specific Redfish/NVOS compatibility adapters before those
workflows work. The task does not invent power-shelf vendors, hardware identity,
credentials, or successful test outcomes. TCP connectivity proves reachability,
not protocol fidelity or successful NICo ingestion. Use separate enrollment
and acceptance procedures against the resulting inventory.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip deployment |
| `namespace` | string | `stratumsim` | No | Namespace for owned resources; existing namespaces are retained |
| `name` | string | `stratumsim` | No | Instance identity; DNS label, at most 40 characters |
| `endpoint_mode` | string | `services` | No | `services` for stable per-device ClusterIPs, or `pod-ports` for observed Pod IP and native ports |
| `image` | string | — | Yes | Compatible runtime image with an explicit version tag or full SHA-256 digest; moving tags such as `latest` and `main` are rejected |
| `dataset_file` | path | — | Yes | Local equipment YAML/JSON inside the workspace; relative paths resolve from the workspace |
| `racks` | list of strings | First rack by sorted label | No | Rack labels to start; `["*"]` selects all; datasets without racks select all equipment |
| `image_pull_secrets` | list of strings | `[]` | No | Existing registry Secret names. When empty, a selected NVCR image and `ngc.api_key` enable the owned `dante-dsx-registry` Secret. |
| `cpu_request` | string | `250m` | No | Container CPU request |
| `cpu_limit` | string | `4` | No | Container CPU limit |
| `memory_request` | string | `512Mi` | No | Container memory request |
| `memory_limit` | string | `8Gi` | No | Container memory limit |
| `timeout_seconds` | integer | `600` | No | Overall deployment and readiness timeout; 1–7200 seconds |

SSH and kubeconfig settings come from the workflow's normal `ssh` and `k8s`
configuration. The remote host needs a working `kubectl`, registry access, and
connectivity to cluster Services. For a selected `nvcr.io` image, a nonempty
workflow `ngc.api_key` creates or refreshes the dedicated `dante-dsx-registry`
Secret before deployment when `image_pull_secrets` is empty. An existing Secret
with that name must be Dante-owned. Explicit `image_pull_secrets` remain
caller-managed and must already exist in the namespace. Kubernetes pulls the
image using these credentials and the task waits for readiness.

## Example

Place a compatible dataset at `equipment.yaml` in the workspace and replace the
image and connection values with your verified runtime and cluster details:

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

ssh:
  ip_address: YOUR_NICO_HOST
  user: YOUR_REMOTE_USER
  ssh_key_path: /absolute/local/path/to/ssh-key
k8s:
  kubeconfig_path: /absolute/remote/path/to/kubeconfig

tasks:
  deploy-stratum-sim:
    image: registry.example.com/lab/stratumsim:YOUR_VERIFIED_VERSION
    dataset_file: equipment.yaml
    racks: [rack-01]

workflows:
  deploy:
    - deploy-stratum-sim
```

When running Dante in Docker, publish the configured Visualizer port, for
example `-p 127.0.0.1:8888:8888`. For a dry-run validation copy, set
`global.exec_mode: dry-run` and `tofu.iac_directory` to the repository's `iac`
directory while retaining the Visualizer and `block_on_exit` settings.

## Results

| Field | Description |
|---|---|
| `namespace`, `name` | Owned instance identity |
| `dataset_sha256` | Canonical dataset identity |
| `api_url` | API Service address, reachable from the cluster/SSH host |
| `devices` | Equipment label, type, containing rack, BMC/NVOS Service addresses, DNS names, and observed port mappings |
| `devices[].unsupported_protocols` | Native protocols without a published management mapping |
| `planned` | True in dry-run; no live API URL or device addresses are invented |

Dry-run validates local inputs and records the intended deployment without
opening cluster or simulator connections. It cannot establish runtime
compatibility, image availability, or endpoint reachability.
