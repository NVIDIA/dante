<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# deploy-dpf

Install prepared DPF Helm releases and apply prepared DPF configuration
manifests to an existing Kubernetes cluster. This task has no source-checkout,
NICo configuration, VM runtime, compiler, or image-build dependency.

Every chart is downloaded, checked against its declared version, and rendered
before the first Helm installation. Missing charts or values files stop the
operation before deployment. Releases then install in order with readiness
checks, followed by manifests in order using `kubectl apply --server-side`.
This supports large CRDs without the client-side last-applied annotation.
Field ownership conflicts fail the task; DANTE does not force ownership.
Failures during installation can leave earlier releases installed; this is not
a transactional cluster rollback.

Include supporting controllers (for example cert-manager, Argo CD, Kamaji,
maintenance-operator and NFD) in the ordered releases, or provision them first
with another workflow. The task does not infer prerequisite versions, networks,
credentials, or DPU cluster topology from NICo. Supply the appropriate
DPFOperatorConfig and DPUCluster manifests for your environment.

`build-dpf` produces DPU **service** charts for consumers to deploy; the DPF
operator itself can use an already published upstream chart. Neither task
adds modeled DPU OS, RShim, or simulation patches. Those belong to the NICo VM
layer. The generated DPF workspace does not use this task: its NICo
prerequisite stage installs DPF on a fresh host. To install DPF with this task
instead, run it before `deploy-nico` against an existing cluster and set
`NICO_SKIP_DPF: "true"` in the NICo prerequisite stage to preserve the
standalone installation, as the full-stack templates do. Other NICo build stages
still follow their own configuration; selecting `deploy-dpf` does not disable
those builds.

## Parameters

| Parameter | Default | Description |
| --- | --- | --- |
| `local` | `false` | Execute on the DANTE runner; otherwise use workspace SSH. |
| `kubeconfig_path` | required | Absolute kubeconfig path on the execution host. |
| `kubectl_path` | `kubectl` | Executable name or path on that host. |
| `releases` | required | Ordered prebuilt releases; must include one named `dpf-operator`. |
| `service_credentials` | `[]` | Explicit random credentials, created only when absent and replicated to DPU clusters. |
| `manifests` | `[]` | Ordered absolute paths to prepared Kubernetes manifests, applied server-side (including CRDs). |
| `timeout_seconds` | `600` | Readiness timeout per Helm release. |
| `chart_registry` | global defaults | Shared chart-cache configuration. |

Each `releases` entry accepts:

| Parameter | Default | Description |
| --- | --- | --- |
| `name` | required | Unique release name within its namespace. |
| `namespace` | `dpf-operator-system` | Namespace, created by Helm when needed. |
| `chart` | required | Published `oci://` chart reference, HTTPS `.tgz` URL, or absolute packaged `.tgz` path. Source chart directories are rejected. |
| `version` | required | Pinned complete SemVer (optional upstream `v` prefix), also checked exactly against the package metadata. |
| `values_files` | `[]` | Absolute paths to values files on the execution host. |

Each `service_credentials` entry accepts:

| Parameter | Default | Description |
| --- | --- | --- |
| `name` | required | Secret name, such as `hbn-user-password`. |
| `namespace` | `dpf-operator-system` | Existing operator namespace. |
| `key` | `password` | Data key containing a random 64-character hexadecimal value. |

Existing values are preserved and validated for the requested key. DPF's
`dpu.nvidia.com/image-pull-secret` label replicates these secrets to tenant
clusters. Credential generation requires Python 3 and does not print values.

## Example

This example assumes the prerequisite controllers, packaged operator chart,
values file, and DPF resource manifest are already prepared on the target host.

```yaml
global:
  block_on_exit: always
  visualizer: {enabled: true, host: 127.0.0.1, port: 8888}
tasks:
  deploy-dpf:
    local: true
    kubeconfig_path: /etc/dpf/kubeconfig
    releases:
      - name: dpf-operator
        namespace: dpf-operator-system
        chart: /srv/dpf/charts/dpf-operator-1.0.0.tgz
        version: 1.0.0
        values_files: [/srv/dpf/operator-values.yaml]
    service_credentials:
      - name: hbn-user-password
        namespace: dpf-operator-system
        key: password
    manifests: [/srv/dpf/cluster.yaml]
workflows:
  deploy: [deploy-dpf]
```

The version above is an example package version; use the exact version of your
prepared chart. Save as `dante.yaml` and run
`dante execute --workspace /absolute/path/to/workspace --config dante.yaml --workflow deploy`.

Results list releases and manifests. `complete` means the Helm releases passed
their waits and the manifests were applied; it does not assert that DPU hardware
provisioning has finished. Dry-run records actions without accessing the host
or cluster and leaves `complete` false.

## Published NVIDIA operator chart

The published operator chart can be consumed directly, preserving its upstream
version spelling:

```yaml
releases:
  - name: dpf-operator
    namespace: dpf-operator-system
    chart: https://helm.ngc.nvidia.com/nvidia/doca/charts/dpf-operator-v26.4.0.tgz
    version: v26.4.0
```

Install its prerequisite releases earlier in the list. On a fresh Kamaji
installation, avoid the default datastore/webhook bootstrap cycle by initially
setting `defaultDatastoreName: ""` and `kamaji-etcd.datastore.enabled: false` in
Kamaji's values. Include the prepared default DataStore resource in `manifests`
so DANTE applies it after Kamaji is ready. A subsequent deployment can set
`defaultDatastoreName: default`, keeping the DataStore managed through the
manifest. This requires no temporary relaxation of webhook failure policies.
Use the actual cluster storage class and scheduling configuration in the
prerequisite values files.
