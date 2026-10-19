<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# VM artifact bundles

Select one OCI reference for the complete NICo VM artifact set matching the
AMD64 or ARM64 deployment host. DPU guests remain ARM64 in both profiles. A v1 bundle
contains the source snapshot used to configure the simulator, Scout, runtime
helpers, boot media, firmware for every VM, the CNI package, and installation
metadata. Its manifest pins all six VM disks, six native device packages, the
hardware chart, and VM-facing BMC/Core/PXE containers by digest. Those dependencies
are published alongside the bundle under `<bundle-repository>-artifacts`.
Keep that repository when retaining or copying the bundle; copying only the root
manifest does not copy its referenced dependencies.

NICo application and DPF operator/service charts retain their own deployment
configuration. They are not part of the VM bundle. The host still needs the DANTE
VM runtime installed by `install-nico-vm-prereqs`, a working local staging registry,
and the existing NICo/MicroK8s prerequisites.

## Build and publish

Set `build-nico-vm-runtime.bundle.reference` to publish the complete set after
`build-nico-vm-images` and the runtime build. This is separate from the optional
input-addressed build caches. Registry authentication uses the existing Docker
keychain and task `image_registry` authentication.

```yaml
tasks:
  build-nico-vm-runtime:
    working_directory: /var/tmp/dante-native-vm-images
    bundle:
      reference: nvcr.io/0494871591892252/devtech-core/nico-vm-bundle:v1
```

The result's `bundle_reference` contains the resolved digest. Prefer that reference
for repeatable deployments. Internal bundle schema versions use `v1`; release tags
can identify distinct artifact sets.

## Deploy

Within the existing `deploy-nico` configuration, select the bundle once:

```yaml
tasks:
  deploy-nico:
    deploy-nico-vms:
      working_directory: /var/tmp/dante-native-vms
      bundle:
        reference: nvcr.io/0494871591892252/devtech-core/nico-vm-bundle:v1
      dpf:
        enabled: true
```

Run `prepare-nico-dpf` before Core and VM deployment. The orchestrator passes this
selection to preparation explicitly. Preparation resolves the tag to a digest,
verifies and restores the artifacts, regenerates local paths, imports disks,
and stages the VM-facing containers in `prepare-nico-dpf.dpf.registry`. It does
not compile helpers, build disks or containers, or start VMs. Deployment checks
that the prepared bundle matches its selection before starting the stack.
The existing DPF image tag and chart version must match the bundle's build
configuration; the registry, workspace, source checkout, and kubeconfig paths may
change. Scout comes from the bundle.

| Parameter | Default | Description |
| --- | --- | --- |
| `deploy-nico-vms.bundle.reference` | empty | Complete OCI bundle reference with an explicit tag or SHA-256 digest. Empty retains local prepared-workspace behavior. Requires DPF mode. |
| `deploy-nico-vms.bundle.plain_http` | `false` | Allow an explicitly trusted local HTTP bundle registry. |
| `prepare-nico-dpf.bundle.reference` | VM deployment selection | Same selection when invoking preparation independently. Conflicting selections are rejected by the orchestrator. |
| `prepare-nico-dpf.bundle.plain_http` | VM deployment selection | HTTP registry policy for independent preparation. |
| `build-nico-vm-runtime.bundle.reference` | empty | Tagged OCI destination to publish after the runtime build; digest destinations are rejected. |
| `build-nico-vm-runtime.bundle.plain_http` | `false` | HTTP registry policy for publication. |

For a local registry, use `reference: 127.0.0.1:5000/dsx-build/nico-vm-bundle:v1`
and `plain_http: true` on the machine running the task. VM disk transport allows
plain HTTP only for loopback registries; use TLS for remote registries. Loopback references must
be reachable from the deployment host too.

The bundle excludes live VM disks, Kubernetes credentials, proxy certificates,
and runtime ownership state. A missing dependency or checksum mismatch fails
without a build fallback. An existing runtime can only reuse the same resolved
bundle; changing the selection requires destroying the old deployment and removing
its retained runtime first. An interrupted first restore retains an incomplete
owned runtime for inspection; it is not considered deployable. Dry-run records
the selection without contacting a registry or changing the host.
