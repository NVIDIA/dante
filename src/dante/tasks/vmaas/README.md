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
`vpcShard`, plus the `nodepool.vm` side of `shardAllocation`) runs in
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
| [`install-vmaas-host-qemu`](./install_vmaas_host_qemu) | Opt-in, VMaaS labs only: builds QEMU 10.2.4 (pinned tarball + SHA-256) into `/opt/qemu-10.2.4`, linked as `/opt/qemu`, aarch64 system target with KVM, on the VM host, and writes the `vm-daemon.service` user drop-in `60-dante-vmaas-qemu.conf` (`Environment=VM_QEMU_SYSTEM_AARCH64=/opt/qemu/bin/qemu-system-aarch64`, followed by `daemon-reload` only). Also installs the pinned Ubuntu edk2 `qemu-efi-aarch64` 2025.11 `QEMU_EFI.fd` under `/opt/qemu-efi-aarch64` (digest-verified, extracted with `dpkg-deb -x`, distro package untouched): 24.04's edk2 2024.02 takes a Synchronous Exception the moment it is entered at EL2 under KVM nested virtualization, 2025.11+ boots. Needed because KVM nested virtualization (EL2 guests) requires QEMU 10.1.0+ and Ubuntu 24.04 ships 8.2. The distro QEMU stays untouched and running guests are not disturbed: the vm daemon forks the new build only after it is restarted, and hosts pick up `machine_type: virt,virtualization=on` from `deploy-nico-vms` `nested_virtualization: true` when they are recreated |
| [`deploy-vmaas-jump-server`](./deploy_vmaas_jump_server) | The tenant jump server from dsx-sbom's bootstrap chart: an `ubuntu:24.04` pod in the tenant namespace with kubectl and k9s against the tenant API's in-cluster endpoint (`admin.svc`). `microk8s kubectl -n dsx-ll-tenant-0 exec -it deploy/tenant-jump-server -- bash` |
| [`create-vmaas-vm-image`](./create_vmaas_vm_image) | On demand: imports the golden VM root image (`ubuntu-24`, Ubuntu 24.04 arm64 cloud image, 6Gi) through the vm-images service; vm-image-controller renders the CDI DataVolume in the tenant golden namespace the `lab-vm` profile clones from. An existing image is adopted only while its Longhorn volume still has a live replica; one whose data went away with reprovisioned workers (the VmImage still reads Ready) is deleted and imported again |
| [`provision-vmaas-vm`](./provision_vmaas_vm) | On demand, not in any workflow: one `vm-lab` request through compute-api (quota grant, tenant VPC, SSH key like the worker task), followed to RUNNING with the KubeVirt VirtualMachineInstance running on a tenant worker; fails fast when the root-disk clone cannot attach the golden image |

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
| [`install-vmaas-tenant-sdn`](./install_vmaas_tenant_sdn) | Extracts the mirrored tenant kubeconfig to `~/.dante/vmaas/tenant-admin.conf`, seeds the NGC pull secret into `kube-system`, `frr-k8s-system`, `ovn-kubernetes` and `launchlayer` (the `launchlayer` copy carries the reflector annotations that mirror it into every UUID-named VPC namespace, as dsx-sbom's pull-secret syncer does), and installs multus 1.0.9, frr-k8s 0.0.25-1, ovn-kubernetes 1.5.14 (chart profile `values-vmaas-no-dpu-ovn-ic.yaml` + `values-images.yaml`) and reflector 10.0.22 without `--wait` |
| [`provision-vmaas-tenant-worker`](./provision_vmaas_tenant_worker) | Grants the owner tenant quota when missing, ensures a BARE_METAL VPC and an SSH key, then POSTs one request per configured instance type back to back (default `spark-arm-node`, the `nodeType=cpu` worker, and `spark-arm-gpu-node`, the `nodeType=gpu` VM-capacity worker) so the hosts install in parallel, and follows each through request, instance, BareMetalInstance conditions and tenant node until RUNNING + Ready. Adopts existing instances per type |
| [`install-vmaas-tenant-virtualization`](./install_vmaas_tenant_virtualization) | The tenant VM stack in dsx-sbom's wave order: KubeVirt operator + CR (NVIDIA dsx build, `use_emulation` lab knob), CDI operator + CR, longhorn 1.7.2 (default StorageClass, one replica), gpu-operator v26.3.0 (ytl values: sandbox/passthrough mode, driver disabled, DCGM ConfigMap), and Kyverno 3.7.1 with the `vm-launcher-imagepullsecret` ClusterPolicy (dsx-sbom MR 554: attaches the mirrored pull secret to the `default` ServiceAccount of every VPC namespace; `skip_kyverno` leaves it out). Waits for KubeVirt and CDI `Deployed` and for the policy `Ready` |
| [`enable-vmaas-dh-services`](./enable_vmaas_dh_services) | Upgrades the DH `inventory` release with `values/vmaas-services.yaml`: virtual-instance-controller, vm-image-controller, vm-images, sg-shard. After the virtualization install: vm-image-controller exits when the tenant has no `kubevirt.io/v1` API. Deploys the same chart version as `deploy-launch-layer-dh` (`global.defaults.launch_layer_version`, its own `launch_layer_version` / `chart`, or the DH task's result in the same run) |
| [`deprovision-vmaas-tenant-workers`](./deprovision_vmaas_tenant_workers) | `DELETE /v1/instances` for the workers of the given instance types and waits for TERMINATED, the BareMetalInstances and tenant Nodes gone, and the hosts healthy and unreserved again in the allocator |
| [`validate-vmaas-tenant`](./validate_vmaas_tenant) | Retrying tenant check suite: nodes Ready, cluster-node BareMetalInstances RUNNING, SDN and control-plane addons available; with `expect_virtualization` also cpu infra and configured `vm_node_type` workers, KubeVirt/CDI Deployed, longhorn default class, gpu-operator, and eligible live VM capacity |

`deploy-launch-layer-dh` also carries `shardAllocation.nodepool.vm`,
the `vm-lab` VM instance type and the `lab-vm:1.0.0` VM profile;
`enable-vmaas-dh-services` layers `values/vmaas-services.yaml`
(virtualInstanceController, vmImageController, vmImages, sgShard) on the
same release once the tenant has KubeVirt. What is left for a later PR is
the VM request itself (a golden `ubuntu-24` root-disk image on the tenant,
then a `vm-lab` compute-api request).

### Worker roles: `nodeType=cpu` and `nodeType=gpu`

ytl's tenant has two kinds of worker and the manifests depend on it: the
KubeVirt operator and infra, CDI, and the gpu-operator/NFD control
components pin to `nodeType=cpu`; the default VM instance type and gpu-operator
daemonsets select `nodeType=gpu`. KubeVirt supports VM workloads on both roles.
Shard-allocation's live VM source counts a tenant
Node as capacity only when it carries a `nodeType` label, is Ready, is not
cordoned or NoExecute-tainted, and virt-handler has stamped
`kubevirt.io/schedulable=true` on it. dante reproduces the two roles with two
cluster-node profiles (`nke-worker` → cpu, `nke-gpu-worker` → gpu) and two
instance types. v1.1.34 refuses a `nodeType=gpu` profile without
`ready_conditions` (terminal FAILED, `ReadyConditionsMissing`); the lab gate
is `required_labels: {nodeType: gpu}`, which the controller itself stamps two
steps earlier. A site with GPU passthrough uses dsx-sbom's real gate instead
(`kubevirt.io/schedulable`, NFD's `feature.node.kubernetes.io/pci-10de.present`,
`nvidia.com/gpu.present`, `nvidia.com/gpu.workload.config=vm-passthrough`,
`required_allocatable: [nvidia.com/pgpu]`), which gpu-operator provides once a
GPU is visible on the worker.

### CPU-only tenant workers and VMs

For a host without GPUs, provision the existing `spark-arm-node` worker type
and select CPU placement in both VM tasks. The controller assigns the worker's
`nodeType=cpu` label through its `nke-worker` profile. The `lab-vm:1.0.0` profile
already requests 2 vCPUs and 4Gi memory with no GPU resources.

| Task parameter | Default | CPU-only setting |
|---|---|---|
| `provision-vmaas-tenant-worker.instance_types` | `[spark-arm-node, spark-arm-gpu-node]` | `[spark-arm-node]` |
| `provision-vmaas-vm.vm_node_type` | `gpu` | `cpu`; must match the instance type's allocator `node-types` |
| `validate-vmaas-tenant.vm_node_type` | `gpu` | `cpu`; must match the provisioning task |

Place this Helm override on the admin host as `/etc/dante/vmaas-cpu-values.yaml`:

```yaml
shardAllocation:
  serviceConfig:
    allocation:
      instance-types:
        vm-lab:
          node-types: [cpu]
```

Add these task settings to the workspace. Both DH tasks must use the override
because each upgrades the same release with the bundled allocator defaults:

```yaml
tasks:
  deploy-launch-layer-dh:
    chart:
      values_files: [/etc/dante/vmaas-cpu-values.yaml]
  enable-vmaas-dh-services:
    chart:
      values_files: [/etc/dante/vmaas-cpu-values.yaml]
  provision-vmaas-tenant-worker:
    instance_types: [spark-arm-node]
  provision-vmaas-vm:
    vm_node_type: cpu
  validate-vmaas-tenant:
    vm_node_type: cpu
```

CPU placement retains Ready, uncordoned, no `NoExecute` taint, and
`kubevirt.io/schedulable=true` requirements. Provisioning also verifies the
running VMI's actual worker matches `vm_node_type`. Tenant validation still
checks the virtualization stack and CPU infrastructure worker; one CPU worker
may provide both infrastructure and VM capacity. GPU operator installation and
validation retain their existing defaults and independent `skip_gpu_operator`
options. CPU selection does not assert GPU capacity or change GPU labels.
Use `install-vmaas-tenant-virtualization.use_emulation: true` when the worker
lacks usable nested KVM; CPU-only placement itself does not provide nested KVM.

### Mirrored tenant operator images

The chart registry selects Helm packages. Runtime images keep the references
inside those packages and manifests unless an image override is configured.
`install-vmaas-tenant-virtualization` accepts these explicit mirror settings:

| Parameter | Default | Behavior |
| --- | --- | --- |
| `kubevirt_image_repository_prefix` | empty | Mirror registry/namespace for `virt-operator`, `virt-api`, `virt-controller`, `virt-handler`, and `virt-launcher`; retains the pinned NVIDIA DSX image version |
| `cdi_image_repository_prefix` | empty | Mirror registry/namespace for the seven CDI operator/runtime images; retains `v1.63.0` |
| `pull_secret_name` | `ngc-launchlayer-vmaas-dev-registry-creds` | KubeVirt pull secret; mirrored CDI inherits this name unless `cdi_pull_secret_name` selects another |
| `cdi_pull_secret_name` | empty (inherit `pull_secret_name`) | Optional separate CDI Docker registry secret. A distinct name must already exist in tenant namespaces `cdi` and `default` and contain a nonempty `.dockerconfigjson`; it is never overwritten with the private KubeVirt key |
| `ngc_launchlayer_api_key` | `NGC_LAUNCHLAYER_API_KEY` environment value | Creates the NVCR KubeVirt secret and, when CDI inherits that secret, the CDI secrets. With no key, the selected secrets must already exist |

First copy the exact pinned images to the selected namespace, verify their
manifest digests and required architecture, and grant the runtime key pull
access. These settings do not publish or substitute image versions:

```yaml
tasks:
  install-vmaas-tenant-sdn:
    image_repository_prefix: nvcr.io/your-org/your-team
  install-vmaas-tenant-virtualization:
    kubevirt_image_repository_prefix: nvcr.io/your-org/your-team
    cdi_image_repository_prefix: nvcr.io/your-org/your-team
```

Empty mirror settings preserve the embedded source references. Only the known
pinned images are redirected; unrelated image names and tags are unchanged.
CDI's operator Pod and CDI custom resource both receive the selected pull
secret, so its controller and importer workloads can pull the mirrored images.
For a registry other than NVCR, provision a matching pull secret in those
namespaces; the NGC key only creates credentials for `nvcr.io`.

When private KubeVirt images and mirrored CDI images require different keys,
pre-provision `dante-runtime-registry` with the CDI mirror credential in the
tenant cluster's `cdi` and `default` namespaces, then configure:

```yaml
tasks:
  install-vmaas-tenant-virtualization:
    cdi_image_repository_prefix: nvcr.io/your-org/your-team
    cdi_pull_secret_name: dante-runtime-registry
```

The task checks both CDI secrets before changing either operator and preserves
the KubeVirt credential. CDI also creates importer and clone Pods in VM VPC
namespaces named by their UUID. Provision the same CDI secret name there before
creating those workloads, or configure the tenant Reflector to mirror that
separate secret only to the intended UUID namespaces. The existing private
KubeVirt secret reflection and Kyverno policy do not distribute a differently
named CDI secret. Do not replace the private KubeVirt secret with the CDI key.

Kamaji's cfssl certificate job is pinned to `v1.6.5` through the bundled etcd
chart's `kamaji-etcd.jobs.cfssl.tag` setting.

### Nested virtualization on the nico-local lab

The managed hosts are KVM guests on the station. For their kubelets'
KubeVirt to use real KVM, the station must expose EL2 to them: the host
kernel needs `kvm-arm.mode=nested` (Grace / Neoverse V2 has FEAT_NV2;
`KVM_CAP_ARM_EL2` then returns 1), QEMU must be 10.1.0 or newer
(`install-vmaas-host-qemu`, which also points the vm daemon at it through a
systemd user drop-in), and the host VMs must be started with
`-machine virt,virtualization=on,accel=kvm` (`deploy-nico-vms`
`nested_virtualization: true`, honored by the vm tool's new `machine_type`
stack field; existing hosts must be recreated for it to apply). Until all
three hold, KubeVirt runs with `use_emulation`.

### Nested virtualization (live on station-2 since 2026-09-17)

The tenant workers see `/dev/kvm` when the managed hosts run with the
virtual EL2 exposed. What that takes on a Grace station, all automated:
kernel `kvm-arm.mode=nested`; `install-vmaas-host-qemu` (QEMU 10.2.4 in
`/opt/qemu`, the vm-daemon drop-in, and the pinned edk2 2025.11 firmware,
because 24.04's edk2 faults at EL2); `deploy-nico-vms`
`nested_virtualization: true`, which gives ARM64 hosts
`machine_type: virt,virtualization=on`, that firmware and
`cpu_model: host,sve=off` (the host's nested KVM does not emulate ZCR_EL2,
so an SVE-enabled guest kernel entered at EL2 dies before its console is
up); and `recreate-nico-hosts` to apply those recreate-class fields to
existing hosts. With that in place `install-vmaas-tenant-virtualization`
runs with `use_emulation: false` and virt-handler marks the workers
`kubevirt.io/schedulable=true` on real KVM. `use_emulation: true` remains
available for labs without nested virtualization.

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
    org_id: ncx                      # a tenant (tenant-mgmt); quota is granted per type
    user_id: <user>
    username: <user>
    # instance_types: [spark-arm-node, spark-arm-gpu-node]   # default
    # vpc_id: ...                    # empty: use/create the VPC named vpc_name
  install-vmaas-tenant-virtualization:
    use_emulation: true              # lab only, see below
    lab_sizing: true                 # longhorn CSI/UI at 1 replica on a small tenant
  enable-vmaas-dh-services: {}
  deprovision-vmaas-tenant-workers: {}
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
    - install-vmaas-tenant-virtualization
    - enable-vmaas-dh-services
    - validate-vmaas-tenant
```

```
dante execute --workspace <workspace> --config <file>.yaml -w deploy-vmaas
dante execute --workspace <workspace> --config <file>.yaml -w deploy-vmaas-worker
```

`provision-vmaas-tenant-worker` is idempotent: a non-terminated instance of
each type owned by the org is adopted instead of requesting another.
`deprovision-vmaas-tenant-workers` is the reverse through compute-api
(`DELETE /v1/instances`); the controller runs `kubeadm reset` best-effort and
removes the Node, and the task waits until the hosts are back in the
allocator.

### SDN mode: software overlay versus paired DPU controllers

`install-vmaas-tenant-sdn` installs the software-node profile
`values-vmaas-no-dpu-ovn-ic.yaml`: `ovnkube-control-plane` plus
`ovnkube-single-node-zone` on each worker, with Geneve overlay and interconnect.
Its `pod_mtu: 1392` default accounts for the original lab's nested overlays.
That default is separate from the MTU of a guest NoOverlay CUDN.

A modeled or physical DPU deployment instead needs paired `ovnkube-node-dpu-host`
and DPU-side `ovnkube-node-dpu` controllers, VF pools, CNI/admission configuration,
and configured uplinks/routing. The installer refuses a tenant with nodes
labelled `k8s.ovn.org/dpu-host` before namespace, secret or chart mutations; a
failed node-list query also stops installation. This protects an existing paired
deployment only while its DPU-host nodes are registered and labelled. It does
not inspect the installed release or DaemonSets, so it cannot detect a paired
deployment whose nodes are absent (for example, after worker deprovisioning),
unlabelled or not yet registered. A successful preflight is not proof that the
tenant uses the software profile. Manage all paired deployments through their
owning profile, not this software installer.

The [modeled-DPU profile corrections](../../../../docs/examples/dsx/launchlayer-spark/dpu-profile/README.md)
preserve the lab's guest-network policy, final 32-VF pool partition, and three
OVN management devices, without overriding the upstream-selected guest CUDN MTU.
They are explicitly selected configuration artifacts, not global defaults or a
complete DPU bootstrap/migration workflow. Keep the
existing cluster's default transport unchanged; a NoOverlay guest CUDN can
coexist with an overlay default pod network. Do not switch an existing default
network's transport in place or substitute its pod MTU for the CUDN MTU.

## Real infrastructure facts these tasks encode

- **Kamaji must exist before the TenantControlPlane.** dsx-sbom applies the
  TCP at ArgoCD sync wave -50 and the operator at wave 0 and relies on Argo
  retrying; `deploy-kamaji` waits for the CRDs, operator, etcd and DataStore
  so `create-vmaas-tenant-control-plane` never races it.
- **Nothing in dsx-sbom mirrors the tenant kubeconfig into the launch-layer
  namespace**, although six DH services mount it there (`values-dh.yaml`,
  `tenant-kubeconfig` volume, `optional: true` on most, `optional: false`
  on `shardAllocation`). `mirror-vmaas-tenant-kubeconfig` creates that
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
- **Deleted workers can re-register briefly.** On delete the bare-metal
  instance controller runs `kubeadm reset` and deletes the Node ("worker
  node cleanup complete"), but the host keeps running until NICo reimages
  it, and its kubelet was seen re-creating the Node object minutes later
  (Ready, with no BareMetalInstance behind it). The objects vanish once the
  host is wiped; `deprovision-vmaas-tenant-workers` therefore waits for
  TERMINATED *and* the Node to be gone at the same time, then for the host
  to be back in the allocator.
- **shard-allocation does not queue.** A request whose instance type has no
  free host at that instant is rejected ("reject capacity", FAILED within
  seconds, seen live when the gpu worker was requested right after the
  first worker's delete). A released host reappears in the allocator only
  after NICo's cleanup and rediscovery (tens of minutes), so
  `provision-vmaas-tenant-worker` waits for a healthy, unreserved
  bare-metal node in the allocator's `nodes` table before it POSTs.
- **The DH VMaaS services need KubeVirt on the tenant first.**
  vm-image-controller indexes `kubevirt.io/v1` VirtualMachines at startup
  and exits when the API is absent, taking the Helm `--wait` with it (seen
  live). The instance types the workers need live in the same release, so
  the services are a separate upgrade (`enable-vmaas-dh-services`) after
  `install-vmaas-tenant-virtualization`.
- **Every launch-layer service account must be bound to the Vault Agent
  role.** `bootstrap-event-bus-vault` writes
  `auth/kubernetes/role/launch-layer-vault-agent` with an explicit
  `bound_service_account_names` list (a `vault write` replaces the list, it
  never merges); a service whose account is missing sits in PodInitializing
  with "service account name not authorized" from vault-agent-init (seen
  live for sg-shard and virtual-instance-controller). The four VMaaS
  accounts are on the list now; re-run that task on an existing lab.
- **Everything pinned to `nodeType=cpu` shares one worker on the lab, and
  the NKE image reserves half of it.** The NKE cloud-init writes
  `/etc/default/kubelet` with `--cpu-manager-policy=static
  --reserved-cpus=0-1`, sized for 72-core GB200 hosts; on a 4-vCPU lab
  host that leaves 2 allocatable CPUs, and ovn-kubernetes control plane,
  KubeVirt infra, CDI, the gpu-operator operator and longhorn's 3x4 CSI
  sidecars + 2 UI replicas exceeded them (109% requested, `OutOfcpu`).
  Two knobs: the lab cluster-node profiles carry `kubelet_extra_args`
  (`cpu-manager-policy: static`, `reserved-cpus: "0"`), which the
  bare-metal instance controller writes to that same file before
  `kubeadm join` (so it takes effect on the next join, not on a running
  node); and `lab_sizing` trims longhorn to one replica each
  (values/longhorn-lab.yaml). ytl keeps both defaults. longhorn's driver
  deployer only re-deploys the CSI sidecar Deployments when their image
  version changes ("has already been deployed"), so a changed replica count
  never reaches existing ones; with `lab_sizing` the task deletes the
  stale Deployments and restarts the deployer, which recreates them at the
  requested size.
- **Large manifests cannot travel as script environment.** dante exports
  every script env var, and the kernel rejects a single environment string
  above 128 KiB (E2BIG) for every child process; the KubeVirt CRD is ~450
  KiB. `install-vmaas-tenant-virtualization` stages the manifests as files
  (`nico.Client.StageFile`, over SSH stdin) and applies them server-side
  (they also exceed the last-applied annotation limit).
- **The pool's VM node pool key is `vm`, not `kubevirt`.** Every published
  build (v1.1.0-rc.1 through v1.1.34) reads
  `nodepool.vm.{enabled,mode,kubeconfig-path,full-sync-interval}`; a
  `kubevirt` key is silently ignored.
- **The controller loads the tenant kubeconfig per reconcile**, so the
  mirrored Secret can appear after the controller started (the volume is
  `optional: true`); no restart is needed once
  `mirror-vmaas-tenant-kubeconfig` has run.

## VPC namespace image pull (dsx-sbom MR 554)

virt-launcher pods run in the VPC namespace vpc-shard creates (named after
the VPC UUID, labelled `k8s.ovn.org/primary-user-defined-network`) and pull
from the vmaas-dev org, so that namespace needs the NGC pull secret. Two
pieces provide it, mirroring production:

- `install-vmaas-tenant-sdn` seeds the pull secret into the tenant
  `launchlayer` namespace with reflector's `reflection-allowed`,
  `reflection-auto-enabled` and `reflection-auto-namespaces` (UUID regex)
  annotations. reflector, already part of the SDN release set, mirrors that
  copy into every matching namespace as it appears. reflector never adopts a
  same-named secret it did not create; a hand-copied secret must be deleted
  for the mirror to take over.
- `install-vmaas-tenant-virtualization` installs Kyverno (upstream chart
  3.7.1, chart defaults) and the `vm-launcher-imagepullsecret` ClusterPolicy
  from `assets/manifests/tenant/kyverno-vm-launcher-imagepullsecret.yaml`:
  an admission rule appends the secret to the `default` ServiceAccount of a
  labelled namespace on create or update, and a `mutateExistingOnPolicyUpdate`
  backfill rule patches ServiceAccounts that already exist when the policy is
  created. The backfill target name is the literal `default` (the MR templates
  it; Kyverno's mutate-existing authorization pre-check compares that name
  against the background controller's `resourceNames: ["default"]` RBAC).
  Production installs Kyverno before the VM stack; dante installs it after
  the first worker joined, and the create-time backfill covers namespaces
  made in between. Kyverno's mutating webhook covers ServiceAccount create
  and update in every namespace except `kube-system` with the default
  `failurePolicy: Fail`, so while its admission controller is down, `default`
  ServiceAccount creation anywhere on the tenant waits for it (as in
  production). Helm owns the oversized `policies.kyverno.io` CRDs; do not
  `kubectl apply` them.

`validate-vmaas-tenant` checks the Kyverno controllers, the policy's Ready
condition, and that every labelled namespace has the secret and its
`default` ServiceAccount lists it.


## Optional source image builds

The application deployment tasks accept `build_images: false` by default,
`gitlab_repo`, and `image_build` options. When enabled they clone and build on
the DANTE runner, stream the images to the target, push from the target to the
configured registry, and deploy with generated image values. See the
[source image build parameters and examples](../../../../docs/pages/docs/Tasks/dsx-source-image-builds.md).

## Final Helm values files

VMaaS release tasks accept explicit files already present on the target host.
Use these to select published image references and chart-supported pull-secret
settings. Files apply in listed order after chart-shipped and bundled values.
Chart registry caching continues to select the pristine chart package.

| Task parameter | Supported release keys | Default |
| --- | --- | --- |
| `deploy-kamaji.values_files` | Single Kamaji release | No extra files |
| `install-vmaas-tenant-sdn.releases.<name>.values_files` | `multus`, `frr-k8s`, `ovn-k8s`, `reflector` | No extra files |
| `install-vmaas-tenant-virtualization.releases.<name>.values_files` | `longhorn`, `kyverno`, `gpu-operator` | No extra files |

```yaml
tasks:
  deploy-kamaji:
    values_files: [/opt/dante/mirrors/kamaji.yaml]
  install-vmaas-tenant-sdn:
    releases:
      reflector:
        values_files: [/opt/dante/mirrors/reflector.yaml]
  install-vmaas-tenant-virtualization:
    releases:
      longhorn:
        values_files: [/opt/dante/mirrors/longhorn.yaml]
      kyverno:
        values_files: [/opt/dante/mirrors/kyverno.yaml]
```

Paths must be absolute and readable. Unknown release keys fail before client
operations. Files for skipped operators are not applied. The temporary FRR
first-install pass still disables its default FRRConfiguration until the CRD
exists; the normal release then receives the final user values. Existing
operator readiness checks and release wait behavior remain in effect.

Files must include chart-supported image and pull-secret values for every
Pod namespace, including hooks and controller-created workloads. They do not
create registry credentials or rewrite hard-coded operator manifests; use
`kubevirt_image_repository_prefix` and `cdi_image_repository_prefix` for
those supported pinned-image selections.

## Tenant and jump-server image selections

`create-vmaas-tenant-control-plane.images` selects supported Kamaji fields.
It leaves Kubernetes and konnectivity versions at their task-configured values.

| Parameter under `images` | Purpose | Default |
| --- | --- | --- |
| `control_plane_repository` | Registry/namespace for `kube-apiserver`, `kube-controller-manager`, and `kube-scheduler` | Kamaji default |
| `core_dns_repository` | Registry/namespace to which kubeadm appends `coredns` | Kamaji default |
| `core_dns_tag` | Explicit CoreDNS tag; required with `core_dns_repository` | Kamaji default |
| `konnectivity_server_repository` | Full proxy-server image repository without tag | Kamaji default |
| `konnectivity_agent_repository` | Full proxy-agent image repository without tag | Kamaji default |
| `pull_secret_name` | Existing Docker registry Secret in the host tenant namespace | No extra credentials |
| `pull_secret_namespaces` | Additional tenant namespaces to receive that mirror Secret after the API is ready; explicitly including `launchlayer` enables UUID-only VPC reflection | Empty: copy only to `kube-system` |

When a pull Secret is selected, Dante attaches it to a dedicated host-side
control-plane ServiceAccount. For a new control plane it first starts only the
API, then waits for `/readyz`, copies the Secret to tenant `kube-system`, and
attaches it to the CoreDNS and konnectivity-agent ServiceAccounts. Only then
does it enable the requested addons. This bootstrap does not wait for a worker
or addon Pod before installing its credentials. Existing control planes keep
their running addons while credentials are refreshed. Existing readiness
checks still run after the complete control-plane manifest is applied.

To prepare mirrored tenant releases during a complete workflow, explicitly list
their namespaces under `images.pull_secret_namespaces`. The selected host-side
mirror Secret must already exist. It must have a different name from the
private VMaaS pull Secret. Dante verifies that the tenant API server and cluster
UID differ from the host before copying credentials. It preflights every
destination, preserves identical unmanaged Secrets, and refuses conflicting
unmanaged Secrets. Updates to its own copies preserve unrelated metadata and
use `resourceVersion` checks. Credential data is never put in process arguments
or logs.

```yaml
tasks:
  create-vmaas-tenant-control-plane:
    images:
      pull_secret_name: dante-runtime-registry
      pull_secret_namespaces:
        - cdi
        - default
        - launchlayer
        - reflector
        - longhorn-system
        - kyverno
        - gpu-operator
  install-vmaas-tenant-virtualization:
    cdi_pull_secret_name: dante-runtime-registry
```

`kube-system` is always included. Only an explicitly selected `launchlayer`
copy receives Reflector annotations, restricted to UUID namespace names. The
tenant Reflector must then be installed before VPC importer/clone Pods rely on
those copies. This prepares mirror credentials before the SDN and virtualization
tasks without replacing the private KubeVirt/SDN credentials or changing image
repositories. Existing empty-list behavior remains unchanged.

`deploy-vmaas-jump-server.image` selects a full image reference and defaults
to `ubuntu:24.04`. Its optional `pull_secret_name` names an existing Secret in
the host tenant namespace. Other Helm release namespaces require their own
existing registry Secrets and chart-supported pull-secret values.

```yaml
tasks:
  create-vmaas-tenant-control-plane:
    kubernetes_version: v1.36.0
    konnectivity_version: v0.28.6
    images:
      control_plane_repository: nvcr.io/0494871591892252/devtech-core
      core_dns_repository: nvcr.io/0494871591892252/devtech-core
      core_dns_tag: v1.14.2
      konnectivity_server_repository: nvcr.io/0494871591892252/devtech-core/proxy-server
      konnectivity_agent_repository: nvcr.io/0494871591892252/devtech-core/proxy-agent
      pull_secret_name: dante-runtime-registry
  deploy-vmaas-jump-server:
    image: nvcr.io/0494871591892252/devtech-core/ubuntu:24.04
    pull_secret_name: dante-runtime-registry
```

Publish compatible images at these references before using the example.
These settings do not change a worker's containerd sandbox image; Pod pull
Secrets do not authenticate containerd's sandbox image pull.

### Kamaji DataStore readiness schema

When upgrading an existing Kamaji release, `deploy-kamaji` stages the
selected chart once and uses that same chart for the Helm upgrade. Before
starting the upgraded operator, it adds only missing DataStore status
fields (`conditions`, `observedGeneration`, and `ready`) from that chart's
individual DataStore CRD file. Helm does not upgrade existing CRDs itself.

This bounded repair preserves existing spec validation and webhook
configuration. Conflicting field definitions or storage versions fail
before mutation; UID and resourceVersion checks reject concurrent changes.
Original CRDs are saved with mode0600 under
`~/.dante/vmaas/kamaji-crd-backups/`. A metadata-only update requests normal
DataStore reconciliation after a repair. The task waits for genuine ready
status at the current generation before completing. Older selected charts
without this readiness contract retain their existing DataStore check.
This does not replace or fully upgrade the chart's other CRD schemas.

When the selected chart supports kubelet JSON patches, the same preparation
adds only its missing `configurationJSONPatches` property to the existing
TenantControlPlane CRD. For an existing NICo `carbide-dpf-cluster` running
Kubernetes1.34 in the selected namespace, the task verifies the live
DPUCluster UID and TCP owner reference before adding NVIDIA's kubelet
compatibility patches. They remove `crashLoopBackOff` and
`imagePullCredentialsVerificationPolicy` and explicitly disable
`KubeletCrashLoopBackOffMax` and `KubeletEnsureSecretPulledImages`.

Unrelated JSON-patch operations and custom feature gates are retained.
Conflicting operations, ambiguous feature-gate edits, foreign owners and
concurrent changes fail without overwriting those settings. The task does
not change TCP Kubernetes versions, images, other tenants, or guest files.
After upgrading Kamaji it verifies the actual tenant `kube-system/kubelet-config`
ConfigMap through the TCP-owned admin kubeconfig. The selected operator
must really generate the compatible fields; accepting the CRD/TCP schema
alone is insufficient and stale generated output causes a readiness failure.
If Helm leaves the same operator pod template and generated DPF configuration
is still incompatible, the task requests one guarded rollout of that
Helm-owned Kamaji Deployment to refresh its cached schema. This also covers
an interrupted earlier repair. A normal Helm rollout or already-compatible
output requires no extra restart. Existing tenant control-plane Deployments
and Pods are preserved.
Existing guest configurations require the normal supported join or refresh
flow after the producer is fixed. This upgrade check does not add compatibility
to an independently selected newer Kamaji operator during NICo prerequisites.
