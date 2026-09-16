<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# VMaaS task build guide

This directory contains the DANTE tasks that port LaunchLayer VMaaS's
host-side bootstrap (dsx-sbom `components/kamaji` and
`components/launchlayer-vmaas-compute-bootstrap`, as deployed on
`ytl-dev2-dh1`) into idempotent, live-verified Go tasks. Each task wraps
its own shell logic (from `pkg/dsx/vmaas`) against an existing
NICo/MicroK8s cluster over SSH, the same way `tasks/launch-layer` does.

VMaaS runs VMs on a **tenant Kubernetes cluster** whose control plane
Kamaji hosts on the DH cluster. The VM business logic
(`virtualInstanceController`, `vmImageController`, `vmImages`, `sgShard`,
`vpcShard`, plus the `nodepool.vm` side of `shardAllocationPool`) runs in
the host DH launch-layer release and reaches the tenant through a
kubeconfig mounted at `/opt/launchlayer/admin.conf`. Tenant worker nodes
are bare-metal hosts provisioned through compute-api with a
`compute-form: baremetal-node` instance type; the bare-metal instance
controller joins them with `kubeadm`.

Run `deploy-launch-layer-dh` before `deploy-vmaas`; the latter assumes the
DH release and MetalLB (installed by `deploy-nico-prerequisites`) are up.
ArgoCD glue from dsx-sbom (Applications, sync waves, the
`register-argocd-cluster` Job, the pull-secret CronJob) is intentionally
not reproduced.

## Tasks (`deploy-vmaas` workflow, host side)

| Task | Purpose |
|---|---|
| [`deploy-kamaji`](./deploy_kamaji) | Installs or upgrades the Kamaji operator (`oci://ghcr.io/nvidia/charts/kamaji` 1.4.0, image `ghcr.io/nvidia/kamaji:v1.36.0-26.6.4`) and waits for its CRDs, Deployment, etcd and `default` DataStore |
| [`apply-vmaas-tenant-resources`](./apply_vmaas_tenant_resources) | Creates the tenant bootstrap namespace (`dsx-ll-tenant-0`) and the NGC `fcypcg1knhby/vmaas-dev` pull secret |
| [`create-vmaas-tenant-control-plane`](./create_vmaas_tenant_control_plane) | Applies the `TenantControlPlane` (k8s v1.36.0, konnectivity v0.28.6, optional pinned MetalLB address) and waits for Ready, the admin kubeconfig Secret and `/healthz` |
| [`mirror-vmaas-tenant-kubeconfig`](./mirror_vmaas_tenant_kubeconfig) | Copies `<tenant>-admin-kubeconfig` into `launchlayer-dh` (and any other consumer namespace) as `tenant-admin-kubeconfig` |
| [`validate-vmaas-bootstrap`](./validate_vmaas_bootstrap) | Post-bootstrap check suite; fails the task if any check fails |
| [`deploy-vmaas-jump-server`](./deploy_vmaas_jump_server) | The tenant jump server from dsx-sbom's bootstrap chart: an `ubuntu:24.04` pod in the tenant namespace with kubectl and k9s against the tenant API's in-cluster endpoint (`admin.svc`). `microk8s kubectl -n dsx-ll-tenant-0 exec -it deploy/tenant-jump-server -- bash` |

## Tasks (`deploy-vmaas-worker` workflow, first tenant worker)

The tenant control plane has no kubelet behind it until a bare-metal host
joins it. The join is LaunchLayer's own cluster-node flow, driven by one
compute-api request: shard-allocation places a `compute-form:
baremetal-node` instance type, compute-provisioning creates the
BareMetalInstance with `is_cluster_node` and the `cluster_node_profile`
selector, NICo installs the host OS, and the bare-metal instance
controller SSHes in and runs `kubeadm join` against the tenant API through
the mirrored kubeconfig, then waits for the node to be Ready. Because that
wait sits inside the controller's 30-minute Joining budget and a node
cannot be Ready without a CNI, the SDN is installed into the empty tenant
cluster *before* the worker is requested.

| Task | Purpose |
|---|---|
| [`apply-launch-layer-settings`](../launch-layer/apply_launch_layer_settings) | (tasks/launch-layer) PATCHes the settings payload, including the `nke-worker:1.0.0` cluster-node profile, into the running settings service |
| [`deploy-launch-layer-dh`](../launch-layer/deploy_launch_layer_dh) | (tasks/launch-layer) upgrades the DH release with the `spark-arm-node` instance type (`compute-form: baremetal-node`, `cluster-node-profile: nke-worker:1.0.0`) and the controller's longer SSH command timeout |
| [`install-vmaas-tenant-sdn`](./install_vmaas_tenant_sdn) | Extracts the mirrored tenant kubeconfig to `~/.dante/vmaas/tenant-admin.conf`, seeds the NGC pull secret into `kube-system`, `frr-k8s-system` and `ovn-kubernetes`, and installs multus 1.0.9, frr-k8s 0.0.25-1, ovn-kubernetes 1.5.14 (chart profile `values-vmaas-no-dpu-ovn-ic.yaml` + `values-images.yaml`) and reflector 10.0.22 without `--wait` |
| [`provision-vmaas-tenant-worker`](./provision_vmaas_tenant_worker) | Ensures a BARE_METAL VPC and an SSH key, POSTs one `spark-arm-node` request to compute-api and follows request, instance, BareMetalInstance phase and tenant node until RUNNING + Ready (or fails with the controller's status) |
| [`validate-vmaas-tenant`](./validate_vmaas_tenant) | Tenant check suite: nodes Ready, cluster-node BareMetalInstances RUNNING, multus/frr-k8s/ovn-kubernetes/reflector and the control plane's CoreDNS and konnectivity addons available, no pod stuck |

Later PRs add the tenant virtualization/storage installs (KubeVirt, CDI,
gpu-operator, longhorn) and the vmaas services overlay for
`deploy-launch-layer-dh` (`shardAllocationPool.nodepool.vm`,
`virtualInstanceController`, `vmImageController`, VM profiles and a VM
instance type).

## Running it

Add the tasks to a workflow in the workspace config and execute it:

```yaml
tasks:
  deploy-kamaji: {}
  apply-vmaas-tenant-resources: {}   # NGC_LAUNCHLAYER_API_KEY in the environment
  create-vmaas-tenant-control-plane:
    replicas: 1                      # dsx-sbom sites use 3
    # tenant_api_ip: 192.0.2.10      # optional; empty lets MetalLB assign
  mirror-vmaas-tenant-kubeconfig: {}
  validate-vmaas-bootstrap: {}
  deploy-vmaas-jump-server: {}
  apply-launch-layer-settings: {}
  deploy-launch-layer-dh: {}
  install-vmaas-tenant-sdn: {}       # NGC_LAUNCHLAYER_API_KEY in the environment
  provision-vmaas-tenant-worker:
    org_id: ncx                      # a tenant with quota (tenant-mgmt)
    user_id: <user>
    username: <user>
    # vpc_id: ...                    # empty: use/create the VPC named vpc_name
  validate-vmaas-tenant: {}

workflows:
  deploy-vmaas:
    - deploy-kamaji
    - apply-vmaas-tenant-resources
    - create-vmaas-tenant-control-plane
    - mirror-vmaas-tenant-kubeconfig
    - validate-vmaas-bootstrap
    - deploy-vmaas-jump-server
  deploy-vmaas-worker:
    - apply-launch-layer-settings
    - deploy-launch-layer-dh
    - install-vmaas-tenant-sdn
    - provision-vmaas-tenant-worker
    - validate-vmaas-tenant
```

```
dante execute --workspace <workspace> --config <file>.yaml -w deploy-vmaas
dante execute --workspace <workspace> --config <file>.yaml -w deploy-vmaas-worker
```

`provision-vmaas-tenant-worker` is idempotent: a non-terminated instance of
the same type owned by the org is adopted instead of requesting another.
Deleting the worker is a compute-api `DELETE /v1/instances`, the same as
any bare-metal instance; the controller runs `kubeadm reset` best-effort
and removes the Node.

### SDN mode: overlay without DPU, and how to flip it

dsx-sbom sites install ovn-kubernetes with
`values-vmaas-nooverlay-dpu-host.yaml`: the host runs `ovnkube-node-dpu-host`
and offloads OVS/OVN to a BlueField DPU running the DPF-managed
`ovnkube-node-dpu`, with FRR advertising pod routes (no overlay). The
nico-local lab's tenant hosts are VMs with no DPU, so dante uses the same
chart's `values-vmaas-no-dpu-ovn-ic.yaml` profile: `ovnkube-control-plane`
+ `ovnkube-single-node-zone` on each worker, Geneve overlay, interconnect
mode. Multus, frr-k8s and reflector are identical in both modes.

To run the DPU-host mode on real hardware: point
`OVNKubernetesValuesFile` (pkg/dsx/vmaas/vmaas.go) at
`values-vmaas-nooverlay-dpu-host.yaml`, add the site's
`ovnkube-node-dpu-host` values (`mgmtPortVFsCount`, node selector) to
`assets/values/ovn-kubernetes.yaml`, set `pod_mtu` for the site's links
(1440 on 1500-byte links), and make sure DPF provisions the DPU side
(`ovnkube-node-dpu` DPUService) for the tenant cluster; that DPU side is
outside dante's scope today.

## Real infrastructure facts these tasks encode

- **Kamaji must exist before the TenantControlPlane.** dsx-sbom applies the
  TCP at ArgoCD sync wave -50 and the operator at wave 0 and relies on Argo
  retrying; `deploy-kamaji` waits for the CRDs, operator, etcd and DataStore
  so `create-vmaas-tenant-control-plane` never races it.
- **Nothing in dsx-sbom mirrors the tenant kubeconfig into the launch-layer
  namespace**, although six DH services mount it there (`values-dh.yaml`,
  `tenant-kubeconfig` volume, `optional: true` on most, `optional: false`
  on `shardAllocationPool`). `mirror-vmaas-tenant-kubeconfig` creates that
  copy; run it before enabling the vmaas services in the DH release or the
  pool pod stays Pending.
- **Single-node labs have no `node-role.kubernetes.io/control-plane` label.**
  dsx-sbom pins Kamaji, its etcd and the TCP pods to control-plane nodes;
  dante leaves scheduling unconstrained (a site can re-add affinity through
  values) and sizes the TCP requests for a lab instead of 8Gi/2000m limits.
- **The tenant API address is optional.** ytl-dev2-dh1 pins it through a
  dedicated MetalLB `/32` pool; on the lab, leaving `tenant_api_ip` empty
  lets MetalLB assign from its pools and Kamaji records the address it got.
- **`[]string` task options take no `default:` list tag.** `default:"[ns]"`
  is loaded as the literal string `[ns]` and kubectl then looks for a
  namespace called `[ns]` (seen live). The package defaults an empty list
  to `launchlayer-dh` instead.
- **A pull secret per tenant namespace.** dsx-sbom runs a 5-minute CronJob
  to copy the NGC secret into the tenant's namespaces;
  `install-vmaas-tenant-sdn` seeds them once, idempotently, after creating
  the namespaces.
- **The SDN must be registered before the first worker.** The bare-metal
  instance controller's Joining phase waits for the joined node to be
  Ready (v1.1.34, inside `joining_timeout_minutes`); without a CNI the node
  never is, so the worker request would end FAILED. Installing the SDN
  into an empty tenant cluster works because every SDN workload is a
  DaemonSet/Deployment that simply schedules when the node appears.
- **A Kamaji tenant has no control-plane nodes.** The ovn-kubernetes
  no-DPU profile pins `ovnkube-control-plane` to
  `node-role.kubernetes.io/control-plane`; the overlay sets `affinity:
  null` or it never schedules. Same for frr-k8s and reflector, which
  carry no such affinity.
- **`kubectl` is not a given on the admin host.** A fresh MicroK8s station
  has only `microk8s kubectl`; every tenant-side script defines
  `kubectl()` as that fallback so `--kubeconfig <tenant>` works either
  way.
- **multus and ovn-kubernetes must name the same default network.**
  multus delegates every pod to `clusterDefaultNad`
  (`default/cluster-network` in dsx-sbom); the ovn-kubernetes chart renders
  that NAD from `global.clusterDefaultNad`, which the vmaas DPU profiles set
  and the no-DPU profile leaves at `default/ovn-primary`. With the names
  apart no pod sandbox can be created on the worker (seen live). The
  overlay sets both from one constant.
- **The ovn-kubernetes control plane must be un-pinned twice.** The no-DPU
  profile pins `ovnkube-control-plane` to `node-role.kubernetes.io/
  control-plane` and the subchart's default to
  `ngn2.nvidia.com/hosttype=NGN-MASTER`; a Kamaji tenant has neither label
  on any node. `affinity: null` only removes the profile's value (the
  subchart default returns), so the overlay replaces the node-selector
  term list with one every Linux node matches.
- **frr-k8s cannot be installed in one Helm pass with
  `defaultFrrConfig.create`.** Its CRDs are a subchart and the default
  FRRConfiguration is in the same release; Helm refuses ("no matches for
  kind FRRConfiguration"). The task installs without the default config
  first when the CRD is absent, then upgrades with it.
- **The controller loads the tenant kubeconfig per reconcile**, so the
  mirrored Secret can appear after the controller started (the volume is
  `optional: true`); no restart is needed once
  `mirror-vmaas-tenant-kubeconfig` has run.
