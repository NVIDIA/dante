<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->
# build-nico-vm-runtime

Build simulation runtime helpers and installer media from an existing
`build-nico-vm-images` workspace. Run this task on the VM build host before
`prepare-nico-dpf` or `deploy-nico-vms`. It reuses the exported DPU and host disks,
compiles the proxy and installer helpers, packages PXE media, stages the unchanged
vendor CNI image, and publishes the hardware chart and media to the workspace's
local staging registry. It does not rebuild VM disks or deploy Kubernetes resources.
Proxy helpers and PXE containers match the host architecture. DPU firmware
installers and the CNI inside the ARM64 DPU guests retain their ARM64 architecture.
Publication checks the ELF architecture of each runtime executable and records
separate host profiles so an AMD64 deployment cannot select an ARM64 host payload.

The PXE builder container must already be published. A missing builder fails
without a container build fallback. By default, runtime outputs remain in the
local workspace and staging registry. Set `artifact_cache: true` to reuse the
selected PXE/CNI and vmctl caches. Missing entries can be built locally. Publishing
missing cache entries also requires `image_registry.artifact_publish: true`;
`artifact_tag` selects read-only bundle aliases and cannot be combined with
publication. The consolidated bundle workflow enables cache publication and
records verified, decorated aliases for deployment.

| Parameter | Default | Description |
| --- | --- | --- |
| `build_cache.root` | empty | Absolute build-host Cargo cache directory. Defaults to `/var/tmp/dante-cargo-cache-UID/v1`; use the same path across build tasks. |
| `build_cache.cold` | `false` | Disable Docker layer reuse. Requires an explicit fresh cache root; see the [benchmark procedure](deploy-nico.md#measuring-build-cache-performance). |
| `build_cache.rebuild` | `false` | Invalidate local Docker RUN layers while retaining Cargo caches for warm-dependency benchmarks. |
| `working_directory` | required | Existing, inactive, owned `build-nico-vm-images` workspace on the runner. |
| `image_registry` | global registry | Published PXE builder and cache sources. Includes `repository`, `tag`, `images`, `artifact_tag`, `artifact_publish`, and `vm_images`. The builder must already exist; PXE/CNI overrides retain their input digest suffixes. |
| `bundle.reference` | empty | Publish one complete VM bundle for the current AMD64 or ARM64 host to this explicit OCI repository and tag after the build. For example, `nvcr.io/0494871591892252/devtech-core/nico-vm-bundle:v1`. Empty disables bundle publication. |
| `bundle.plain_http` | `false` | Allow an explicitly trusted local HTTP registry for bundle publication. |
| `artifact_cache` | `false` | Reuse input-addressed PXE/CNI and vmctl artifacts. Registry writes additionally require `image_registry.artifact_publish: true`. |

```yaml
global:
  block_on_exit: always
  visualizer: {enabled: true, host: 127.0.0.1, port: 8888}
  image_registry:
    repository: nvcr.io/0494871591892252/devtech-core
tasks:
  build-nico-vm-runtime:
    working_directory: /var/tmp/dante-native-vm-images
    bundle:
      reference: nvcr.io/0494871591892252/devtech-core/nico-vm-bundle:v1
workflows:
  build-vm-runtime: [build-nico-vm-runtime]
```

Save this as `/var/tmp/dante-runtime-workspace/dante.yaml`, then run:

```bash
dante execute --workspace /var/tmp/dante-runtime-workspace --config dante.yaml --workflow build-vm-runtime
```

The build host needs the helper compilers, Docker, Skopeo, Helm, Python/PyYAML,
and the source checkout and Scout binary recorded by the image build. No cluster
is required. The task refuses an activated or destroyed workspace and takes the
same lifecycle lock as deployment.

Results include `working_directory`, `deployment_stack_path`, `receipt_path`,
`cache_images`, `bundle_reference`, and `complete`. `bundle_reference` records the
immutable digest of the complete published bundle when publication is selected.
See [VM artifact bundles](vm-artifact-bundles.md) for deployment and scope. A cache publication build records all three resolved
PXE-static, PXE-final, and CNI references in `cache_images`; ordinary local or
read-only builds leave that map empty. The receipt records SHA-256 hashes of required runtime artifacts.
Preparation checks it before configuring the host. A missing or changed artifact
fails without rebuilding. Dry-run validates configuration and records the action
without creating directories or running tools.

The DSX image publication action includes this task in `images-publish-all`.
See the [full build bundle](https://github.com/NVIDIA/dante/blob/main/ci/dsx-publication/README.md#full-dpf-and-vm-build-bundle)
for runner prerequisites, task order, and publication scope.

## Optional remote execution

| Parameter | Default | Description |
|---|---|---|
| `local` | `true` | Preserve runner-local execution. Set `false` to run through global SSH configuration, with every path interpreted on the target. |

```yaml
tasks:
  build-nico-vm-runtime:
    local: false
    working_directory: /home/lab/nico/vm
    image_registry:
      repository: nvcr.io/0494871591892252/devtech-core
    artifact_cache: false
```

Use the same target and workspace as `build-nico-vm-images`. Authentication,
archive staging, runtime packaging and optional bundle publication run on that
target. A failed SSH connection never falls back to local execution. Existing
configurations that omit `local` retain their behavior.

## Optional HTTP registry lookup

| Parameter | Default | Description |
| --- | --- | --- |
| `registry_insecure` | `false` | Permit HTTP manifest lookup only for the host in `image_registry.repository`. Docker daemon trust must already allow that registry; other hosts retain normal TLS behavior. |

For an explicitly selected local registry, add the following to this task configuration:

```yaml
registry_insecure: true
image_registry:
  repository: lab-host:5000/nico
```
