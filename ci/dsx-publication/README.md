<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# DSX publication in GitHub Actions

The image and chart workflows build the DSX publication commands, prepare their
workspace configuration, and upload inventory and publication reports. They use
the repository Actions secret `DSX_NVCR_KEY` to publish to NGC.

Merge the workflow definitions into the repository's default branch, `main`, to
make their **Run workflow** controls available in Actions. Once registered,
select `main`, `dev`, or another branch containing these definitions when
dispatching a run. The workflow branch supplies the Actions configuration and
runner setup scripts.

The publication implementation is checked out separately at `source_ref`. The
image workflow defaults to `5a2c377e92e2640dba4f1160e5addc67a7f493c0`, which
runs large NICo build scripts from private temporary files to avoid the OS
command-argument size limit. The chart workflow defaults to
`28fab190e66a9f0614bfe0c2443de660d5f1c465`. These revisions supply the Go commands,
catalogs, source pins, and example workspaces. Keeping that checkout separate
allows the same workflow definitions to run from both `main` and `dev` without
bringing the rest of `dev` into `main`. To test a publisher change, set
`source_ref` to a branch, tag, or commit containing both publication commands
and their dependencies. The workflow branch and `source_ref` can differ.

## Runners and prerequisites

The workflows use the repository's existing shared Linux runners. Image
publication uses `linux-amd64-cpu32` for native amd64 prerequisite images, then
`linux-arm64-cpu32` for the ARM64 publication job. The first job passes its image
digests to the second through a workflow artifact. The RMS-release-only profile
skips the amd64 prerequisite job. No new runner registration, VM provisioning,
or SSH connection between runners is required.

The amd64 job checks the selected profiles' NICo compiler, runtime, core,
machine-validation and x86 boot-artifact images in NGC before building. It
reuses the appropriate leaf of an existing complete manifest, or publishes
missing leaves for the later ARM64 job. Missing x86 boot artifacts are built
natively on amd64; their ARM64 container variant only packages the resulting
files. The ARM64 job verifies the handoff's publisher commit, workflow,
repository and source revision, then restores the exact required images by
digest. It skips x86 boot generation only when both verified packaging variants
are available. Final multi-platform tags are assembled with both architectures.
Registry authentication, network, digest, and architecture errors fail the run.

Image inventory runs use GitHub's `ubuntu-24.04` runner. Charts use the shared
`linux-amd64-cpu4` runner by default. The image catalog contains both ARM64 and
amd64 image targets; the primary publication platform is ARM64.

The workflows install Go and Python and the required publication tools.
Image builds need Docker with Buildx 0.14 or later, Skopeo, Helm 3, Bazelisk,
mold, a native compiler and common build tools. The selected runner account
must be able to install missing packages and use Docker without an interactive
sudo prompt.

The runners need space for source checkouts, Docker layers, Bazel caches, Rust
build outputs, and boot artifacts. The preflight requires at least 150 GiB
free on the workspace and Docker filesystems. Builds of missing components must
reach the pinned source repositories and language/package mirrors. Cache hits
reuse NGC images without checking out those private sources. Private
NVIDIA GitLab sources use SSH port 12051 and require network access and an
authorized source identity. These access rights are separate from the NGC key.

## Secrets and variables

Configure these under **Settings → Secrets and variables → Actions**.

| Name | Kind | Purpose |
| --- | --- | --- |
| `DSX_NVCR_KEY` | Secret | NGC API key with read/write access to the destination organization/team. The default is `nvcr.io/0494871591892252/devtech-core`; charts use the corresponding OCI repository. |
| `DSX_BUILD_SSH_KEY` | Optional secret | SSH private key authorized for private source repositories. Omit when the selected runner already supplies the necessary SSH identity/agent. |
| `DSX_BUILD_KNOWN_HOSTS` | Optional secret | Trusted SSH host-key entries for source servers. Include the `[gitlab-master.nvidia.com]:12051` entry when using that source. Omit when the runner already has the required host trust. |
| `NGC_LAUNCHLAYER_API_KEY` | Optional secret | Entitlement for original private Launch Layer chart downloads when the required packages are unavailable in the destination. |
| `NGC_EXCHANGE_API_KEY` | Optional secret | Entitlement for original private Exchange chart downloads when needed. |

Use a trusted source for SSH host keys. A key for pushing images to NGC does
not grant GitLab source access or access to private upstream Helm repositories.
Image inventory needs no registry credentials. Chart inventory resolves and
downloads packages, so it may need read access to NGC and upstream charts even
though it does not push anything.

Each run uses its own Docker, Helm, and SSH configuration. The workflow removes
that authentication directory, its SSH agent when created, and the Buildx
builder on exit. It retains publication reports, leaves Docker images alone,
and removes the run's disposable source checkouts and build artifacts. Shared
runner VMs are ephemeral; reuse across runs comes from artifacts already
published to NGC. API keys are excluded from the Go compiler environment; chart
keys are supplied only to the chart publisher. SSH connections use strict
host-key verification.

## Workflow inputs

| Input | Workflow | Default | Behavior |
| --- | --- | --- | --- |
| `source_ref` | Images | `5a2c377e92e2640dba4f1160e5addc67a7f493c0` | Revision of the separate publisher checkout. Must contain the DSX publisher code and example workspaces. |
| `source_ref` | Charts | `28fab190e66a9f0614bfe0c2443de660d5f1c465` | Revision of the separate publisher checkout. Must contain the DSX publisher code and example workspaces. |
| `runner` | Images | `linux-arm64-cpu32` | Native ARM64 publication runner. Inventory always uses `ubuntu-24.04`. |
| `amd64_runner` | Images | `linux-amd64-cpu32` | Native amd64 runner for prerequisite compiler and NICo core images. |
| `runner` | Charts | `linux-amd64-cpu4` | Runner for chart inventory/publication. |
| `workflow` | Images | `images-inventory-all` | Choose inventory or publication, for all profiles, the base profile, CI NICo, or the RMS release profile. |
| `workflow` | Charts | `charts-inventory` | Choose `charts-inventory` or `charts-publish`. |
| `image_repository` | Images | `nvcr.io/0494871591892252/devtech-core` | Destination image repository; original image names are retained. |
| `chart_repository` | Charts | `oci://nvcr.io/0494871591892252/devtech-core` | OCI parent repository; original chart names are retained. |
| `timeout_minutes` | Images | `600` | Publication job timeout; full source builds can take several hours. |

Image workflow choices are `images-inventory-all`, `images-publish-all`,
`images-inventory`, `images-publish`, `images-inventory-ci-nico`,
`images-publish-ci-nico`, `images-inventory-rms-release`, and
`images-publish-rms-release`. Buildx builder names are managed by the workflow.
Chart runs have a fixed 120-minute timeout.
Image publication runs are serialized across branches to avoid competing
uploads of the same immutable tags.

## Test and publish

After merging the workflow definitions into `main`, open **Actions → Dante DSX
image publication → Run workflow**, keep `images-inventory-all`, and run it.
This verifies the publisher build and produces the image catalog without
building or pushing images. The equivalent GitHub CLI command is:

```bash
gh workflow run dante-dsx-images.yml --repo NVIDIA/dante --ref main \
  -f workflow=images-inventory-all
```

Run **Dante DSX chart publication** with `charts-inventory` to resolve and
download chart packages without uploading them:

```bash
gh workflow run dante-dsx-charts.yml --repo NVIDIA/dante --ref main \
  -f workflow=charts-inventory
```

Once the shared runners have source access and the NGC secret is
available, choose `images-publish-all` to publish images. Choose
`charts-publish` to publish charts. Download the reports from each run's
**Artifacts** section to inspect its inventory and publication results.

Image publication reuses destination tags that already contain the required
platform. Change the selected source revision/tag when publishing changed
source; an unchanged tag is not a general source-content comparison. Some
grouped builds can rebuild local images while publishing only missing ones.
Chart publication skips an identical package and rejects different content at
an existing name/version. Source-built charts use content-derived versions;
source checkout and packaging can still occur on each run.

For the complete catalog, source requirements, and local workspace options,
see the pinned
[image publication guide](https://github.com/NVIDIA/dante/blob/5a2c377e92e2640dba4f1160e5addc67a7f493c0/docs/pages/docs/Tasks/publish-dsx-images.md)
and
[chart publication guide](https://github.com/NVIDIA/dante/blob/28fab190e66a9f0614bfe0c2443de660d5f1c465/docs/pages/docs/Tasks/publish-dsx-charts.md).

## Consolidated bundle publication

**Dante DSX bundle publication** (`dante-dsx-bundle.yml`) gathers all configured
DSX image profiles, the complete chart catalog, and the native vmctl catalog
for both shared runner architectures into NGC. It reuses existing component
versions, builds missing artifacts, then publishes verified aliases under the
requested bundle tag. The existing individual image and chart workflows remain
available.

The workflow definition and CI tooling belong on `main`. `source_ref` defaults
to `dev` and is resolved once before any build; every job checks out that exact
commit. This does not merge the application changes from `dev` into `main`.

```bash
gh workflow run dante-dsx-bundle.yml --repo NVIDIA/dante --ref main \
  -f source_ref=dev -f tag=demo-20261006
```

| Input | Default | Behavior |
| --- | --- | --- |
| `tag` | Required | Bundle tag, 1–128 ASCII letters, digits, periods, underscores or hyphens, beginning with a letter, digit or underscore. For example, `gg-test-1.0.0`, `1.0.0` or `Release_1`. |
| `source_ref` | `dev` | Source branch, tag or commit; resolved to one commit for all jobs. |
| `repository` | `nvcr.io/0494871591892252/devtech-core` | NGC organization/team parent for every artifact family. |
| `arm64_runner` | `linux-arm64-cpu32` | Native ARM64 images, devices, tools and QEMU builds. |
| `amd64_runner` | `linux-amd64-cpu32` | Native amd64 prerequisite images, devices, tools and QEMU builds. |
| `chart_runner` | `linux-amd64-cpu4` | Chart acquisition, repackaging and publication. |
| `timeout_minutes` | `120` | Timeout for each build job, 1–1440 minutes. |

Use the same secrets and source access described above. Each runner must have
passwordless sudo and enough disk space for its builds. Registry credentials
are temporary and removed on exit. ORAS 1.3.4 handles both multi-platform images
and vmctl's custom OCI artifact formats. The two vmctl jobs do not install
services or change the runner's host QEMU installation.

The bundle contains:

- Every concrete image in `images-publish-all`: base, CI NICo and RMS release.
  Each version retains its identity and gains the suffix, for example
  `v2.9.0-demo-20261006`. Builds and cache lookups use the original catalog
  versions, so choosing a new bundle tag does not force source rebuilds.
  Fully cached image groups skip source checkout and compilation. A group with
  missing images uses its existing cache-aware source build. After publication
  succeeds, the workflow copies each verified image by digest to its bundle
  alias. Content-derived DPF images also retain the
  publisher's build-input hash; the manifest records both the canonical build
  reference and the aliases Dante needs to resolve the selected bundle.
- Every chart from `charts-inventory`, including the dependency closure and
  source variants. Chart names and `appVersion` remain unchanged. The suffix
  is part of the chart's semantic version, before build metadata:
  `1.2.3-demo-20261006+source.abc`. Vendored dependencies inside parent packages
  retain their original versions and constraints. Charts are repackaged
  deterministically and a conflicting existing name/version fails the run.
- Native vmctl device packages for amd64 and ARM64; all cataloged Go helpers,
  including `mlx5-control` and `mlx5-backend`, for both guest architectures;
  the matching native `vm` and `vm-library` executables; and native QEMU
  runtimes including the firmware shipped in the QEMU installation. These use
  vmctl's original content-addressed cache keys plus suffixed OCI aliases.
- The five standalone blank-disk recipes: the legacy 128 GiB host and 12 GiB
  DPU disks, the 16 GiB DPF DPU disk, and the 20 GiB DPF host disks for both
  guest architectures. The amd64 job builds these with pinned Packer and QEMU
  disk tools; they do not boot guests or require KVM.

Bootstrapped/scenario guest images, imported boot firmware packages, and
generated PXE/DPF PXE containers need deployment-specific configuration and
disk/firmware inputs; some recipes also require KVM/vsock access. The shared
runner labels alone do not supply those inputs or guarantee those capabilities.
These families are explicitly listed as exclusions in the manifest. This
workflow does not deploy guests or invent firmware inputs. Native QEMU itself
does not require KVM to compile.

The bundle keeps the exact user tag at `dsx-bundles:<tag>` and in every component
report. Image and vmctl aliases append that tag when the result fits the OCI
128-character limit. Longer combinations use a deterministic hash of the
original component version and the full bundle tag, retaining a readable
prefix. Chart versions retain the literal suffix when the result is valid
SemVer; tags with underscores, empty dot-separated parts, or other incompatible
prerelease syntax use a deterministic version derived from the same inputs.
The manifest records every resulting reference, so consumers use the original
bundle tag regardless of these component-specific limits. Spaces, slashes,
colons and other characters outside OCI tag syntax are not accepted.

Before builds begin, `dsx-bundle-inputs:<tag>` reserves the tag for the exact
publisher and workflow-tooling commits. Retry the same inputs to resume a
partial publication; use a new tag for changed source or tooling. Existing
identical immutable artifacts are reused, and conflicting aliases fail.
Native amd64 image digests are bound to the source, workflow, repository and
bundle suffix before the ARM64 job can use them.

The final job requires successful image, chart and both vmctl jobs. It verifies
all reported registry digests and publishes the completed manifest at:

```text
nvcr.io/0494871591892252/devtech-core/dsx-bundles:<tag>
```

A failed run may have uploaded components and a reservation, but does not
publish a completed bundle. The manifest contains exact references, digests,
source commits, image profiles and exclusions. Component reports and the
completed manifest are also uploaded as Actions artifacts.

### Select a bundle for Dante

Dante's existing registry settings are used to consume the bundle; there is no
new application-level `bundle_tag` field. Install Python with PyYAML and ORAS,
and authenticate ORAS/Docker to NGC using your normal credential mechanism.
Fetch a completed bundle and verify every component tag against its recorded
digest:

```bash
python3 ci/dsx-publication/bundle.py fetch \
  nvcr.io/0494871591892252/devtech-core demo-20261006 bundle.json
```

Use a clean Dante source checkout at `publisher_commit` from `bundle.json`.
The workspace configurator selects the image profile and explicit top-level
charts used by that deployment. Chart selections use original catalog versions
from the manifest, including source build metadata where present. Multiple
versions of the same chart can exist in a bundle; selecting a version avoids
substituting the wrong source profile or dependency into a deployment.
The deployment's upstream source revisions must also match the selected
profile's `source_revisions` in the manifest. The configurator does not rewrite
task-specific source pins; different NICo inputs produce different DPF content
hashes even when the Dante checkout matches.

```bash
python3 ci/dsx-publication/configure-bundle.py bundle.json /path/to/dante.yaml \
  --source /path/to/pinned-dante --profile ci-nico \
  --chart vault=0.25.0 --output /path/to/dante-bundle.yaml
```

Select every top-level chart your deployment needs with another `--chart`
argument (the example selects Vault only), or provide its exact version in the
input workspace's `global.chart_registry.charts`. This is a selection of the
deployment's charts, not a new release tag per component. The configurator
preserves the rest of the workspace, applies the selected image profile's exact
registry settings and suffixed chart versions, and leaves nested dependencies
inside their parent packages. It rejects ambiguous/missing selections and a
source checkout that differs from the bundle. Run your usual Dante workflow
with the resulting workspace.

The vmctl cache continues resolving artifacts by exact build-input keys in the
bundle's repository. Host-specific QEMU keys include the host toolchain and
package inputs: a different deployment host may require a local rebuild.
Existing Dante registry fallback behavior is unchanged; selection of a bundle
is not an offline/no-build guarantee.

## Full DPF and VM build bundle

`images-publish-all` runs the normal container publication profiles, then the
standalone DANTE tasks from `docs/examples/dsx/images/bundle.yaml` in order:

1. `build-dpf` builds and publishes DPF service containers/charts and Scout.
2. `build-nico-vm-images` consumes that Scout output and published BMC inputs.
3. `build-nico-vm-runtime` prepares installer media and runtime artifacts.
4. `publish-nico-vm-images` publishes the resulting VM images.

The runner must be native ARM64 with usable KVM and vhost-vsock, passwordless
sudo, a user systemd session, QEMU/ARM firmware, Packer, and an ARM64 compiler.
Use a dedicated prepared runner without running VM workloads: the image build
configures its user VM daemon. Full publication fails its preflight before
container publication when required devices/tools are absent. The generic CPU
runner selection is not a guarantee of virtualization support; select a runner
with these capabilities. No build is dispatched by editing this workflow.

Inventory and targeted container-only publication workflows remain unchanged.
The default publisher source is `dev`, which includes the standalone tasks;
set `source_ref` to a reviewed full commit when a reproducible pin is required.
Old publisher revisions lacking the bundle command fail explicitly. Internal
artifact tags are `v1`, service charts `1.0.0`, and binary versions `v1.0.0`.
The NICo source remains pinned to a full commit and is shared by both builds.

`reports/build-bundle.json` records completed tasks and the first failure.
The batch command invokes the same DANTE task implementations, with their
configuration overrides and client dry-run behavior. It exits after the
finite build; interactive workspace Visualizer/block-on-exit defaults remain
in YAML. The action does not deploy the built VM fleet.
