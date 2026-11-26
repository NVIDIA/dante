<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# provision-nvke-csc

## Overview

Creates the common-services cluster (CSC) of a simulated DSX site with
`nvkectl bootstrap site`, the path that production CSCs use. No Tier-0
components are involved. The cluster has one node: the site's `csc-host`
guest, which must boot the NVKE node image.

The task runs on the workflow's SSH target, which is the host of the
simulated site. It reaches the guest through the site's `vm` CLI as the site
operator, inside the dsx-site host container when the site runs in one. The
task runs in these steps, and each step uses its own SSH session:

1. **Prepare the guest.** The task checks the TPM and `kubeadm`. It formats the
   guest's empty data disk once and mounts it for containerd, kubelet and etcd
   (`data_volume`). On every run it checks the bind mounts. Before the first
   bootstrap, it moves a directory that already has content (for example
   containerd's, when an older run installed the packages first) onto the
   volume. On a bootstrapped node it leaves such a directory in place and
   logs a warning, because a move would stop the cluster's pods. It installs a kubelet drop-in with `--max-pods`
   (`max_pods`), because the site spec has no field for the pod limit. It reads
   the TPM endorsement-key thumbprint with `get_tpm_pubhash`.
2. **Start the bootstrap.** The task fetches the bootstrap clients (`tools`) on
   the target, checks their SHA-256, and streams them into `guest_dir`. It
   writes the site spec: one node at `node_ip` with the TPM thumbprint, the
   Kubernetes version, OVN-Kubernetes, the pod and service CIDRs, etcd
   encryption, the optional `kubeletConfig.systemReservedMemory`, the
   optional `cluster.oidcProviders`, and `spire.upstreamCA: true`. It creates
   the SPIRE upstream CA in the guest once and keeps it. When registry
   credentials are set, it logs nerdctl in to the registry. It then validates
   the spec with `nvkectl bootstrap site --dry-run` and starts the bootstrap
   under systemd as `dante-nvke-bootstrap.service`, with
   `--nvke-controller-image`, `--provisioned-provider-image` and `--timeout`.
3. **Wait.** The task polls the bootstrap in 10-minute slices. A dropped SSH
   session costs one poll, not the bootstrap. DANTE retries a failed poll up
   to five times.
4. **Host routes** (`host_routes`). With `host_container`, the site networks
   are in the host container's network namespace, not the host's. The task
   routes each CIDR through the container's address, so host-side clients
   (`deploy-ncpdk`, `kubectl`) reach the API server. Guests already
   reach the host's bridge address through the container, so no route is
   needed in that direction. The route is not persistent: after a host
   reboot, run the task again.
5. **Collect.** The task copies the admin kubeconfig, the cluster CA and the
   etcd encryption key to `dir` on the target with mode `0600`. It reads the
   node name, which NVKE derives from the CAPI Machine name, and checks
   whether the target itself can reach the API server.

The task records what it created in `<dir>/<cluster_name>.dante-state.json`
on the target: that it started the bootstrap, and each host route it added. A route that was
already there is used but not recorded. `destroy-nvke-csc` removes only what
this record lists.

A rerun is safe. If the cluster exists, the task only collects. If the
bootstrap is still running, the task waits for it. If the last bootstrap
failed, the task stops and prints the end of its log. Set `retry_failed` to
start a new bootstrap.

nvkectl removes the control-plane `NoSchedule` taint after the bootstrap, so
workloads can run on the single node.

## Requirements

- The workspace SSH connection. The SSH user needs passwordless `sudo`, and
  Docker when `host_container` is set.
- A dsx-site simulator deployed by `deploy-dsx-site`, with `csc-host` booted
  from the NVKE node image. The image provides the TPM, `kubeadm` at
  `k8s_version`, containerd, the SPIRE agent, `get_tpm_pubhash`, `openssl` and
  `python3`.
- `python3` and `curl` on the target.
- When `nvke_controller_image` or `provisioned_provider_image` names a
  registry image, that image readable from the guest; set the registry login
  for a private registry. With `artifacts_dir`, the task loads both images
  from their archives into the guest, and uses them for the image settings
  left empty; the archives must be there.
- After the task runs: for `deploy-ncpdk`, a route
  from the target to `node_ip` (`host_routes`). The result reports this as
  `api_reachable`.

## Parameters

| Parameter | Type | Default | Required | Description |
| --- | --- | --- | --- | --- |
| `skip` | boolean | `false` | No | Skip the task. |
| `host_container` | string | `dsx-site-host` | No | dsx-site host container that runs the site's `vm` CLI. Empty when the site runs on the host itself. |
| `operator` | string | `ubuntu` | No | Site operator who owns the VM daemon. |
| `guest` | string | `csc-host` | No | VM that becomes the cluster's node. |
| `guest_dir` | string | `/opt/dante-nvke` | No | Absolute directory in the guest for the clients, the site spec, the SPIRE CA and the run logs (`run/bootstrap.log`). |
| `dir` | string | `/var/lib/dante/nvke` | No | Absolute directory on the target for the tool cache, the kubeconfig, the CA and the etcd encryption key. |
| `cluster_name` | string | `dsx-sim-csc` | No | Kubernetes cluster name. |
| `node_name` | string | guest host name | No | Node name in the site spec. |
| `node_ip` | string | `10.44.0.13` | No | The guest's management address. |
| `k8s_version` | string | `1.36.3` | No | Kubernetes version, without a leading `v`. |
| `cni_name` | string | `ovn-kubernetes` | No | CNI plugin. nvkectl supports only OVN-Kubernetes. |
| `cni_version` | string | — | No | OVN-Kubernetes version. Empty uses the node agent's default. |
| `pod_cidr`, `service_cidr` | string | `10.244.0.0/16`, `10.96.0.0/16` | No | Cluster CIDRs. They must not overlap the site networks. |
| `etcd_encryption` | boolean | `true` | No | Encrypt etcd data at rest. You cannot change this after the cluster is created. |
| `system_reserved_memory` | string | — | No | kubelet system-reserved memory, such as `4Gi`. Empty keeps NVKE's default. |
| `trust_domain` | string | `<cluster_name>.nvke.local` | No | SPIFFE trust domain. |
| `oidc_providers` | list | — | No | `cluster.oidcProviders`: at most 5 entries, each with an https `issuerURL`, `name`, `audiences`, `usernameClaim`, `usernamePrefix` and `caBundle`. You cannot change them after the cluster is created. |
| `max_pods` | integer | `220` | No | kubelet pod limit. `0` keeps kubelet's default of 110. |
| `data_volume` | boolean | `true` | No | Mount the guest's empty data disk for containerd, kubelet and etcd. |
| `artifacts_dir` | string | — | No | Folder on the target with `deploy-dsx-site`'s NVKE artifacts (`nvke.json`). `nvkectl` and the two images below come from there unless set. |
| `nvke_controller_image` | string | from `artifacts_dir` | Without `artifacts_dir` | NVKE controller image, with a tag or digest. |
| `provisioned_provider_image` | string | from `artifacts_dir` | Without `artifacts_dir` | Provisioned cluster-api provider image, with a tag or digest. |
| `tools` | list | — | No | Clients to stage, each `{name, url, sha256}` and an optional `archive`: `nerdctl-full` for nerdctl's full archive, or `tar` with `member` for one file of a tar archive. After staging, `nvkectl`, `kind`, `clusterctl`, `nerdctl`, `helm` and `kubectl` must be in the guest (`kubectl` comes with the node's Kubernetes packages). |
| `registry_host` | string | — | No | Registry to log nerdctl in to. |
| `registry_user`, `registry_token` | string | — | No | Registry login. Environment variables `NVKE_REGISTRY_USER` and `NVKE_REGISTRY_TOKEN`. The token reaches nerdctl on stdin. |
| `env` | map | — | No | Extra `NVKECTL_*` variables, such as `NVKECTL_BOOTSTRAP_NODE_IMAGE`. |
| `timeout_minutes` | integer | `45` | No | nvkectl's `--timeout`, from 5 to 240. DANTE waits 15 minutes longer. |
| `keep_bootstrap_cluster` | boolean | `false` | No | Keep the bootstrap kind cluster in the guest, for debugging. |
| `retry_failed` | boolean | `false` | No | Start a new bootstrap after a failed one. |
| `report_only` | boolean | `false` | No | Only report the cluster from the task's record on the target (`<dir>/<cluster_name>.dante-state.json`): no guest access and no change. The result has `state: present` with the kubeconfig and CA paths, or `state: absent` when there is no record. Teardown workflows use it before `deploy-ncpdk` `delete` and `destroy-ncpdk-site`, which then skip the cluster once it is gone, so the workflow can run again after the site is destroyed. A record whose kubeconfig or CA is missing stops the task. |
| `host_routes` | list | — | No | Site CIDRs, such as `10.44.0.0/15`, that the target routes through `host_container`'s address. Needs `host_container`. |

## Results

| Field | Description |
| --- | --- |
| `cluster_name` | The cluster's name. |
| `kubeconfig_path` | Admin kubeconfig on the target. `deploy-ncpdk` defaults to it. |
| `api_endpoint` | API server URL from the kubeconfig. |
| `ca_path` | Cluster root CA on the target. `deploy-ncpdk` uses it as `ca_file` by default. |
| `node_name`, `node_ip` | The Kubernetes node's name and address. |
| `tpm_ek_thumbprint` | The node's TPM endorsement-key thumbprint in the site spec. |
| `encryption_key_path` | Copy of the etcd encryption key on the target. |
| `site_spec_path` | The site spec in the guest. |
| `api_reachable` | Whether the target reached the API server. |
| `host_routes` | The target's routes to the site networks, as `<cidr> via <address> dev <device>`. |
| `validation` | `provisioned`, or `dry-run`. |

## Example

```yaml
tasks:
  provision-nvke-csc:
    nvke_controller_image: registry.example.com/nvke/nvke-controller:v0.2.0
    provisioned_provider_image: registry.example.com/nvke/cluster-api-provider-provisioned:v0.3.0
    cni_version: 2.4.2
    host_routes: [10.44.0.0/15]
    tools:
      - {name: nvkectl, url: https://artifacts.example.com/nvkectl-linux-arm64, sha256: <sha256>}
      - {name: kind, url: https://github.com/kubernetes-sigs/kind/releases/download/v0.32.0/kind-linux-arm64, sha256: <sha256>}
      - {name: clusterctl, url: https://github.com/kubernetes-sigs/cluster-api/releases/download/v1.13.6/clusterctl-linux-arm64, sha256: <sha256>}
      - {name: nerdctl-full, archive: nerdctl-full, url: https://github.com/containerd/nerdctl/releases/download/v2.3.5/nerdctl-full-2.3.5-linux-arm64.tar.gz, sha256: <sha256>}
      - {name: helm, archive: tar, member: linux-arm64/helm, url: https://get.helm.sh/helm-v4.2.4-linux-arm64.tar.gz, sha256: <sha256>}

workflows:
  nvke-csc:
    - provision-nvke-csc
```

## Dry run

In dry-run, the task validates its settings and returns the planned paths
and routes. It does not connect to the host.

Settings that cannot work fail when the workflow starts, before any task
runs: for example `host_routes` without `host_container`, a CIDR that is not
a network address, or a registry login without all of `registry_host`,
`registry_user` and `registry_token`.

## Teardown

[`destroy-nvke-csc`](destroy-nvke-csc.md) removes what this task recorded.
