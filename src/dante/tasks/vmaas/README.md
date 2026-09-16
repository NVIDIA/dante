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
`register-argocd-cluster` Job, the jump server, the pull-secret CronJob)
is intentionally not reproduced.

## Tasks (`deploy-vmaas` workflow, host side)

| Task | Purpose |
|---|---|
| [`deploy-kamaji`](./deploy_kamaji) | Installs or upgrades the Kamaji operator (`oci://ghcr.io/nvidia/charts/kamaji` 1.4.0, image `ghcr.io/nvidia/kamaji:v1.36.0-26.6.4`) and waits for its CRDs, Deployment, etcd and `default` DataStore |
| [`apply-vmaas-tenant-resources`](./apply_vmaas_tenant_resources) | Creates the tenant bootstrap namespace (`dsx-ll-tenant-0`) and the NGC `fcypcg1knhby/vmaas-dev` pull secret |
| [`create-vmaas-tenant-control-plane`](./create_vmaas_tenant_control_plane) | Applies the `TenantControlPlane` (k8s v1.36.0, konnectivity v0.28.6, optional pinned MetalLB address) and waits for Ready, the admin kubeconfig Secret and `/healthz` |
| [`mirror-vmaas-tenant-kubeconfig`](./mirror_vmaas_tenant_kubeconfig) | Copies `<tenant>-admin-kubeconfig` into `launchlayer-dh` (and any other consumer namespace) as `tenant-admin-kubeconfig` |
| [`validate-vmaas-bootstrap`](./validate_vmaas_bootstrap) | Post-bootstrap check suite; fails the task if any check fails |

Later PRs add the tenant-side SDN and virtualization installs
(multus, frr-k8s, ovn-kubernetes, reflector, KubeVirt, CDI, gpu-operator,
longhorn) and the vmaas values overlay for `deploy-launch-layer-dh`.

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

workflows:
  deploy-vmaas:
    - deploy-kamaji
    - apply-vmaas-tenant-resources
    - create-vmaas-tenant-control-plane
    - mirror-vmaas-tenant-kubeconfig
    - validate-vmaas-bootstrap
```

```
dante execute --workspace <workspace> --config <file>.yaml -w deploy-vmaas
```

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
  to copy the NGC secret into the tenant's namespaces; the tenant-side task
  (next PR) seeds them once, idempotently, after creating the namespaces.
