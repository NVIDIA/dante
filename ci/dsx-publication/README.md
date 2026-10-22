<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# DSX publication in GitHub Actions

The image and chart workflows build the DSX publication commands, prepare their
workspace configuration, and upload inventory and publication reports. They use
the repository Actions secret `DSX_NVCR_KEY` to publish to NGC.

Run the workflows from the repository's default branch, `main`, using their
**Run workflow** controls in Actions. To test an unmerged change, select a
branch containing that change when dispatching a run. The workflow branch
supplies the Actions configuration and runner setup scripts.

The publication implementation is checked out separately at `source_ref`. The
image workflow defaults to `main`, including its standalone VM build tasks.
The chart workflow defaults to
`28fab190e66a9f0614bfe0c2443de660d5f1c465`. These revisions supply the Go commands,
catalogs, source pins, and example workspaces. Keeping that checkout separate
allows the workflow tooling and publisher source to be selected independently.
To test a publisher change, set
`source_ref` to a branch, tag, or commit containing both publication commands
and their dependencies. The workflow branch and `source_ref` can differ.

## Runners and prerequisites

The workflows use the repository's existing shared Linux runners. Image
publication uses `linux-amd64-cpu32` for native amd64 prerequisite images, then
`linux-arm64-cpu32` for the ARM64 publication job. The first job passes its image
digests to the second through a workflow artifact. The RMS-release-only profile
skips the amd64 prerequisite job. No new runner registration or SSH connection
between runners is required.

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

For uncached NICo PXE compiler images, both build paths prepare a copy of the
pinned upstream Dockerfile that creates the x86 linker directory before adding
its `ld.lld` symlink. Native AMD64 packages do not create that directory. The
same preparation supports ARM64 hosts and older selected publisher revisions
without changing their source checkout or invalidating completed image caches.

Transient registry failures receive up to five attempts, with waits of 2, 4,
8, and 16 seconds between attempts (30 seconds of backoff in total). This
covers shared container-cache inspection, pulls and pushes, and publication
NGC login, OCI manifest/blob operations, artifact copies and chart pulls/pushes.
The retry applies to the individual registry operation; source builds and Helm
installs/upgrades are not replayed. Each retry reports its attempt and delay.

Retryable failures include HTTP 408, 429, 500, 502, 503 and 504, plus temporary
transport failures such as connection resets or timeouts. In particular, an
NGC `proxy_auth` 503 is retried even when Docker describes it as a failure to
authorize. Actual authorization denials, certificate validation errors,
invalid manifests, wrong architectures and digest conflicts still fail.
Confirmed missing artifacts keep their existing cache-miss/build behavior,
except private-source images in bundles, which must already exist in NGC.
The job timeout still applies, and cancellation stops further retries.

Bundle image publication uses one `images` job with native matrix entries
`images-arm64` and `images-amd64`. Both publish every selected image group:
NICo, VM support, RMS, LaunchLayer, VMaaS and Exchange, across all selected
source profiles. The `nico-prerequisites-amd64` job prepares x86 boot content
when required. Both image entries wait for that job to succeed or be skipped.
A failure in one image entry does not cancel the other, but prevents bundle
finalization.

Workers use architecture-specific, input-addressed `multiarch-v2` cache tags.
Finalization verifies both workers' source identities, manifest digests and
actual image-config architectures before publishing a shared OCI index for
every runnable container. Docker and Kubernetes select the appropriate leaf.
The two explicitly typed ARM guest payloads (`nico-dpf-build-artifacts` and
`nico-vm-arm64-binaries`) contain DPU build data and remain ARM64. They are not
host runtime containers.

OVS CNI is compiled for both architectures from the same pinned public
`NVIDIA/doca-platform` v26.4.0 source. The original vendor image is ARM-only.
Exact bundle configuration records `dpf_cni_source: public-v26.4.0` so runtime
cache lookup uses the matching source recipe.

VM disks and runtime payloads run in separate `vm-images-arm64` and
`vm-images-amd64` jobs. Each provisions native host, fabric and BMC disks.
The AMD64 job waits for and reuses the verified ARM64 DPU disks; modeled DPUs
remain ARM64 on either host. Both jobs are required for a complete bundle.

VM publication applies the reviewed host adapter through a Go build overlay
to both publication executables, including when `source_ref` is pinned. All
six BMC build arguments select the runner's native architecture; DPU disks
remain ARM64. Updating tooling invalidates the completed VM component record,
while unchanged disk, helper and builder cache entries remain eligible for reuse.

Partial publication can inherit only components that already satisfy these
architecture requirements. An older ARM-only base must rebuild the affected
components before it can become a schema 3 bundle.

Image inventory runs use GitHub's `ubuntu-24.04` runner. Charts use the shared
`linux-amd64-cpu4` runner by default. The image catalog contains both ARM64 and
AMD64 image targets. The standalone image workflow defaults to ARM64; the
consolidated bundle always schedules both architectures.

The workflows install Go and Python and the required publication tools.
Image builds need Docker with Buildx 0.14 or later, Skopeo, Helm 3, Bazelisk,
mold, a native compiler and common build tools. The selected runner account
must be able to install missing packages and use Docker without an interactive
sudo prompt.

The runners need space for source checkouts, Docker layers, Bazel caches, Rust
build outputs, and boot artifacts. The preflight requires at least 150 GiB
free on the workspace and Docker filesystems. Builds of missing public-source
components must reach their pinned repositories and language/package mirrors.

Image publication retains Cargo build caches between jobs on the same runner.
BuildKit builder and node names are stable for the runner account, publication
mode, native architecture and cache-root path. Cleanup removes the daemon with
`docker buildx rm --keep-state`, preserving its Docker state volume for the
next job. A stale daemon from an interrupted job is replaced under a host lock;
each replacement uses the new job's isolated Docker/Buildx authentication.
Concurrent jobs for the same worker wait for that lock until cleanup finishes.

`DSX_CARGO_CACHE_ROOT` optionally selects an absolute persistent host directory;
the default is `/var/tmp/dante-cargo-cache-<uid>/v1`. The helper exports its
resolved path as `DANTE_CARGO_CACHE_ROOT` for Cargo build wrappers. This root
contains shared host dependency caches and the worker locks; it must be outside
the disposable publication directory. Cleanup removes each job's checkouts and
credentials but retains this root and BuildKit state, including after failed
builds. Charts and inventory runs do not initialize either cache. Reuse is local
to a runner and its Docker daemon; changing runners or pruning Docker volumes
can result in a cold build. Operators can remove caches when no publication is
using them to reclaim disk space.

During image publication, `docker-cargo-cache.py` applies the reviewed Cargo
changes to temporary Dockerfile copies. It preserves the original build context,
Dockerfile-specific ignore rules, build arguments, secrets and source checkout.
Changed upstream Cargo instruction shapes fail before Docker starts, so new
source layouts require review. Packaging-only and Go recipes pass through.

| Cargo recipe | Cache behavior |
| --- | --- |
| NICo `dev/docker/Dockerfile.build-container-{x86_64,aarch64}` | Share registry/git downloads during tool installation; installed tools remain in the image. |
| NICo `dev/docker/Dockerfile.release-container-{sa-x86_64,aarch64}` | Share registry/git downloads and retain a target cache per recipe/architecture, alongside existing sccache. |
| NICo `dev/docker/Dockerfile.pxe-build-container` | Share registry/git downloads during tool installation. |
| NICo `crates/{machine-a-tron,bmc-mock}/Dockerfile` | Use the same dependency cache IDs and separate target caches per recipe/architecture. |
| RMS upstream `Dockerfile` / generated `RMS.Dockerfile` | Cache tool-install downloads and workspace compilation at both selected RMS revisions. |
| Dante `rms_test/runtime/docker/Dockerfile.rms` | Cache dependencies and workspace compilation. |
| Dante `rms_test/runtime/docker/Dockerfile.device-environment` | Apply the same cache policy when manually building private seed images. Bundle jobs import this image. |

BuildKit registry/git mounts use common IDs with `sharing=locked`; target mounts
are scoped by recipe and architecture. Compiled runtime binaries are copied out
of target mounts in the build step, before the final image copies them. Only
dependency subdirectories are shared, leaving Cargo tools and configuration in
the image or checkout. Upstream cache-deletion steps are removed from the patched
instructions so they cannot erase other recipes' downloaded dependencies.

The DPF, VM-support and PXE/BFB launchers also use
`DANTE_CARGO_CACHE_ROOT/{registry,git}` when set, including the BFB task's nested
compiler. A separate host lock serializes these consumers, and root PXE/BFB
builds restore host ownership before releasing it. Their target and sccache
directories remain local to the checkout. These host bind mounts and BuildKit's
managed cache mounts are separate stores. Standalone launchers retain their
existing paths when `DANTE_CARGO_CACHE_ROOT` is unset. Updating the selected
publisher source is required to use the updated runtime launchers; the temporary
Dockerfile adapter is supplied by the workflow checkout.

Bundle publication imports private Launch Layer and Stratum images exclusively
from NGC. Each native image worker verifies the selected private images for
**both AMD64 and ARM64** before publishing its image groups. A missing image,
wrong architecture or conflicting digest fails immediately, with no fallback
to cloning private GitLab sources. The initial seeds must be published from
connected hosts using the manual procedure below. The requirements and import
reports record the exact source selections and immutable digests used.

Bundle publication stops after the first failed group or profile, preserving
completed image caches and an incomplete failure report. The separate publisher
retains its default independent-group behavior unless `fail_fast: true` or
`--fail-fast` is selected. The tooling adapter supports this option for older
pinned publisher sources, so operational fixes do not require changing source
pins and invalidating their native image caches.

Source SSH retries DNS lookup failures up to five times with 2, 4, 8 and 16
second delays. It preserves strict host verification and retries only failures
before a connection is established. Authentication, host-key and transfer
failures are returned immediately; source builds are never replayed. Persistent
DNS failures still require recovery of the runner's source connectivity.

Manual private-image builds use NVIDIA GitLab SSH port 12051 and require
network access and an authorized source identity. These access rights are
separate from the NGC key; bundle workers importing those images need NGC access.

## Secrets and variables

Configure these under **Settings → Secrets and variables → Actions**.

| Name | Kind | Purpose |
| --- | --- | --- |
| `DSX_NVCR_KEY` | Secret | NGC API key with read/write access to the destination organization/team. The default is `nvcr.io/0494871591892252/devtech-core`; charts use the corresponding OCI repository. |
| `DSX_BUILD_SSH_KEY` | Optional secret | SSH private key for source builds, including manual private-image seeding. Omit when the builder already supplies the necessary SSH identity/agent. Private-image imports in bundle jobs do not use this key. |
| `DSX_BUILD_KNOWN_HOSTS` | Optional secret | Trusted SSH host-key entries for source builds. Include `[gitlab-master.nvidia.com]:12051` for manual private-image seeding. Omit when the builder already has the required host trust. |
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

## Seed private images from connected hosts

Run this procedure once on a native Linux AMD64 host and once on a native Linux
ARM64 host with the same selected publisher source. Both hosts need authorized
GitLab access, NGC read/write access, Docker access, and the disk space described
above. These builds establish the private images that bundle jobs subsequently
import. The wrapper derives its platform from the host; it does not cross-build.

| Argument | Meaning |
| --- | --- |
| `SOURCE_DIRECTORY` | Publisher checkout containing the source pins to seed. Use the same source commit on both hosts and for the subsequent bundle. |
| `NGC_REPOSITORY` | Destination `nvcr.io/organization/team` used by the subsequent bundle. |

Install Go matching the selected publisher's `src/dante/go.mod` and Python 3.12.
The dependency installer supports Ubuntu 24.04. From the tooling checkout,
install the remaining dependencies and create a Python environment:

```bash
bash ci/dsx-publication/install-prerequisites.sh images
python3.12 -m venv /tmp/dante-private-images-venv
source /tmp/dante-private-images-venv/bin/activate
python3 -m pip install PyYAML==6.0.3
```

Supply `DSX_NVCR_KEY` through your normal secret mechanism. Configure an
authorized SSH agent/identity and trusted `known_hosts`, or provide the optional
`DSX_BUILD_SSH_KEY` and `DSX_BUILD_KNOWN_HOSTS` variables described above. Then
publish from the desired source checkout, using an absolute path if it differs
from the tooling checkout:

```bash
bash ci/dsx-publication/publish-private-images.sh "$PWD" \
  nvcr.io/0494871591892252/devtech-core
```

The wrapper publishes the `launch-layer`, `simulators` and `rms-tests` groups
across the selected source profiles. The current catalog has 19 private seeds
per architecture: 16 Launch Layer services, the Stratum runtime and Rust
builder, and the RMS test device environment. Public companion images in
those groups may also build. This command publishes no charts, VM artifacts,
or complete bundle. Its internal `private-images` inventory tag does not
reserve or publish a bundle tag.

Private seed references use the `prebuilt-v1` contract: image key, exact source
identity and native architecture determine a stable tag independently of the
bundle's Dante tooling commit. An existing tag must retain its digest. If a
private build recipe changes while the selected source identity stays the same,
bump `CONTRACT_VERSION` in `private-images.py` in a reviewed change and seed both
architectures under the new contract before publishing bundles. Do not overwrite
existing seed tags with changed content.

Each invocation uses a separate temporary workspace and prints its retained
reports directory, including on failure. `image-publication.json` records that
host's result; `private-image-requirements.json` lists the selected seed
references for both architectures. Scoped authentication and disposable build
directories are removed on exit. Keep the reports for provenance and retry a
failed seed publication after correcting its cause; verified images remain
reusable.

## Workflow inputs

| Input | Workflow | Default | Behavior |
| --- | --- | --- | --- |
| `source_ref` | Images | `main` | Revision of the separate publisher checkout. Must contain the DSX publisher code and example workspaces. |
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

Open **Actions → Dante DSX image publication → Run workflow**, keep
`images-inventory-all`, and run it.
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

For standalone image source builds, provide source access and the NGC secret,
then choose `images-publish-all`. Complete bundles instead require the private
seeds described above and public-source access on their workers. Choose
`charts-publish` to publish charts. Download the reports from each run's
**Artifacts** section to inspect its inventory and publication results.

Image publication reuses destination tags that already contain the required
platform. Change the selected source revision/tag when publishing changed
source; an unchanged tag is not a general source-content comparison. Some
grouped builds can rebuild local images while publishing only missing ones.
BMC cache tags include a full hash of their source repository and commit,
runtime patch, and build recipe. A patch change therefore selects a new image
even when the upstream commit stays unchanged. Before accepting a cached BMC,
publication verifies its architecture, source revision, and runtime-patch
labels. Missing public-source images are built; private bundle images must be
importable from their seed references. Conflicting or missing labels fail before
the image is added to a bundle. Explicit image/tag overrides remain exact and
must pass the same checks.

Image publication requires a `source_ref` containing this BMC cache support;
use `main` or a pinned commit containing it. Older source revisions are rejected
before compiling the publisher. After updating source or tooling, start a new
run with a fresh bundle tag; rerunning a failed run keeps its original inputs.

Chart publication skips an identical package and rejects different content at
an existing name/version. Source-built charts use content-derived versions;
source checkout and packaging can still occur on each run.

For the complete catalog, source requirements, and local workspace options,
see the pinned
[image publication guide](https://github.com/NVIDIA/dante/blob/5a2c377e92e2640dba4f1160e5addc67a7f493c0/docs/pages/docs/Tasks/publish-dsx-images.md)
and
[chart publication guide](https://github.com/NVIDIA/dante/blob/28fab190e66a9f0614bfe0c2443de660d5f1c465/docs/pages/docs/Tasks/publish-dsx-charts.md).

## Full DPF and VM build bundle

The individual image workflow's `images-publish-all` runs the normal container publication profiles, then the
standalone DANTE tasks from `docs/examples/dsx/images/bundle.yaml` in order:

1. `build-dpf` builds and publishes DPF service containers/charts and Scout.
2. `build-nico-vm-images` consumes that Scout output and published BMC inputs.
3. `build-nico-vm-runtime` prepares installer media and runtime artifacts.
4. `publish-nico-vm-images` publishes the resulting VM images.

The runner must be native ARM64 Linux with passwordless sudo, Docker, at least
300 GiB free on both workspace and Docker filesystems, QEMU/ARM firmware,
Packer, and an ARM64 compiler. `install-prerequisites.sh vm-images` installs
the missing tools. The standalone image workflow uses ARM64; the consolidated bundle uses both
native host architectures. During disk provisioning, package installation and driver/DKMS compilation run directly on
the runner CPU inside an isolated builder container, rather than inside a full
TCG guest. Packer still evaluates the reviewed recipes, and vmctl retains their
parent relationships and build-input cache identities. Small disk-tool
appliances can still use TCG; the package and driver builds do not. Both full CI
publication workflows require a successful ext4 loop-mount probe before
building VM disks on a cache miss. A completed VM component cache hit skips
that container startup and disk provisioning. Bulk filesystem updates use native
loop mounts; libguestfs handles disk inspection, resizing and GRUB updates. The standalone
native task retains the slower libguestfs tar-transfer fallback for hosts
without usable loop devices. The consolidated workflow gives each build job
its own 1440-minute timeout by default.

The builder environment is cached in NGC at
`nico-vm-native-builder:inputs-<digest>`, with its selected native platform and Dockerfile
identity verified before reuse. Builds select its immutable digest and preserve
the required driver provisioning. A new bundle tag does not force a builder or
VM disk rebuild. Older source revisions without the native backend fail the
preflight explicitly.

After a successful VM publication, the consolidated workflow saves a completed
component record at `dsx-vm-component:inputs-<digest>`. A later run with the same
source, tooling, builder, container digests, host toolchain and Ubuntu cloud
inputs verifies that record and its artifacts, then adds the requested bundle
aliases. It skips NICo cloning, Scout extraction, VM disk downloads, provisioning
and runtime packaging. Runtime payload contents use immutable references, so
changing only the bundle tag does not change their archive bytes.

The record retains the Ubuntu checksum snapshot selected before the build and
requires the completed disks' build metadata to prove that snapshot. A later
Ubuntu release does not invalidate a completed publication. All other inputs
are compared again before saving the record; later cache lookups still check
the current Ubuntu release. VM disk configuration names `aarch64` and `x86_64`
are normalized to `arm64` and `amd64` during verification. Runnable container
configurations must use their exact OCI architecture names.

The first successful run with this cache support creates the record. Changed
inputs or a confirmed missing artifact use the normal build path, which can
still reuse individual caches. Authentication, transport, malformed metadata
and digest errors fail explicitly. Cache inspection reads manifests and small
configs; it does not download VM disk layers. Container publication likewise
checks cached groups remotely, downloading layers only when subsequent work
needs them. Restored QEMU packages are verified without repackaging or uploading
them again.

New bundle tags reuse unchanged artifact content. Images, vmctl packages, and
VM artifacts in the same OCI repository are tagged directly from their verified
manifest digest, without traversing or transferring their layers. Cross-repository
copies retain digest-preserving artifact copy behavior. Different content at an
existing destination tag is an error.

Independent image aliases, vmctl aliases and chart publications each run with
at most four workers.
Final bundle verification also uses four workers and checks each distinct
reference once, including runtime aliases and VM cache references. Every required
check must still succeed before the completed bundle manifest is published.
Helm packages keep their requested bundle version inside `Chart.yaml`, so a new
chart version still requires a small deterministic package rewrite; an identical
existing package skips the upload.

The build uses a private command-only vmctl daemon and a temporary Unix socket.
It does not need host KVM/vsock or a user systemd service, and it cleans up its
daemon and builder containers on failure. The deployment fleet retains its
separate KVM/vsock requirements. Direct standalone task configurations can
still select the Packer guest backend; full CI publication selects the native
backend.

Inventory and targeted container-only publication workflows remain unchanged.
The default publisher source is `main`, which includes the standalone tasks;
set `source_ref` to a reviewed full commit when a reproducible pin is required.
Old publisher revisions lacking the bundle command fail explicitly. Internal
artifact tags are `v1`, service charts `1.0.0`, and binary versions `v1.0.0`.
The NICo source remains pinned to a full commit and is shared by both builds.

`reports/build-bundle.json` records completed tasks and the first failure.
The daemon log is streamed during the VM phase, and image/provisioning markers
identify the active work. Budgeted stages also emit an elapsed/remaining-time
heartbeat once a minute.
The batch command invokes the same DANTE task implementations, with their
configuration overrides and client dry-run behavior. It exits after the
finite build; interactive workspace Visualizer/block-on-exit defaults remain
in YAML. The action does not deploy the built VM fleet.

The consolidated workflow also runs the three VM tasks after container
publication. It extracts Scout from the matching verified build-artifacts image
and stages the pinned NICo base, so it does not rerun `build-dpf` or rebuild
already published service containers. The separate portable vmctl matrix still
builds native packages for both runner architectures.

## Consolidated bundle publication

**Dante DSX bundle publication** (`dante-dsx-bundle.yml`) gathers all configured
DSX image profiles, the complete chart catalog, and the native vmctl catalog
for both shared runner architectures, plus a complete six-disk NICo VM profile
and runtime for each host architecture, into NGC. It reuses existing component
versions, builds missing artifacts, then publishes verified aliases under the
requested bundle tag. The existing individual image and chart workflows remain
available.

Run the workflow from `main` to use the current CI tooling, including helper,
device and firmware handling. `source_ref` independently selects the source to
build; it defaults to `main` and is resolved to one exact commit for every job.
The selected workflow branch supplies its own tooling even when `source_ref`
selects a different branch, tag or commit.

```bash
gh workflow run dante-dsx-bundle.yml --repo NVIDIA/dante --ref main \
  -f source_ref=main -f tag=demo-20261006
```

To test an unmerged change, select its branch for both the workflow branch
and `source_ref` to use that branch's tooling and source.
Use a new bundle tag when changing either input.

If an older run fails with `examples/nico-local-dpf/src/flint: No such file or
directory`, its workflow tooling still requires a helper removed from newer
publisher sources. The current builder discovers helpers from the verified
source catalog and builds the shared `nico-flint` shim. Start a new **Run
workflow** from the branch containing this fix; **Re-run failed jobs** retains
the original workflow commit. Use a fresh tag because the previous reservation
belongs to the old source/tooling pair. Existing canonical build artifacts can
still be reused by the new run.

| Input | Default | Behavior |
| --- | --- | --- |
| `tag` | Required | Bundle tag, 1–128 ASCII letters, digits, periods, underscores or hyphens, beginning with a letter, digit or underscore. For example, `gg-test-1.0.0`, `1.0.0` or `Release_1`. |
| `source_ref` | `main` | Source branch, tag or commit; resolved to one commit for all jobs. |
| `launch_layer` | Checked (`true`) | Import prepublished Launch Layer service images from NGC and publish its charts. |
| `vmaas` | Checked (`true`) | Publish VMaaS charts and the shared Launch Layer images and charts. |
| `exchange` | Checked (`true`) | Publish Exchange images and charts. |
| `nico` | Checked (`true`) | Publish NICo/VM-support images, NICo/DPF charts, VM disks, and runtime. |
| `rms` | Checked (`true`) | Publish RMS/simulator images and charts. |
| `vmctl` | Checked (`true`) | Publish vmctl artifacts for both architectures. |
| `base_bundle` | `latest` | For partial publication, an exact completed bundle tag in the destination repository, or the latest eligible successful bundle run. Ignored when all six component checkboxes are checked. |
| `repository` | `nvcr.io/0494871591892252/devtech-core` | NGC organization/team parent for every artifact family. |
| `arm64_runner` | `linux-arm64-cpu32` | Native ARM64 images, devices, tools and QEMU builds. |
| `amd64_runner` | `linux-amd64-cpu32` | Native amd64 prerequisite images, devices, tools and QEMU builds. |
| `chart_runner` | `linux-amd64-cpu4` | Chart acquisition, repackaging and publication. |
| `timeout_minutes` | `1440` | Independent timeout for each build job, from 1–1440 minutes. |
| `finalize_run_id` | Empty | Finalize an existing completed full bundle run using its original verified reports; no component jobs run. Requires the original `tag` and `repository`. |

### Recover finalization without rebuilding components

When component publication completed but manifest assembly did not, dispatch
this workflow from the branch containing the finalizer fix and set `finalize_run_id`
to the original run ID. Retain its exact tag and repository. For example:

```bash
gh workflow run dante-dsx-bundle.yml --repo NVIDIA/dante --ref main \
  -f tag=bundle-2.0.21 -f repository=nvcr.io/0494871591892252/devtech-core \
  -f finalize_run_id=39450474228
```

Recovery shares the normal publication queue, so it can be queued while the
producer finishes. It supports full schema 3 publications from their first
attempt only. Reports must still be available in Actions.
`source_ref`, component checkboxes, runner choices and build timeout inputs are
ignored during recovery.

Before publishing indexes or aliases, recovery verifies the producer workflow,
successful component jobs, immutable report artifact IDs and archive digests,
component identities, and the original NGC input reservation. The reservation,
`publisher_commit` and `tooling_commit` remain those of the original build.
The completed manifest additionally records `finalizer_commit`, `producer_run`
and `input_reservation` so the corrected assembly code and original evidence
remain distinct. Recovery never rebuilds component images or VM disks.

One narrowly checked exception permits a VM job that published everything and
then failed with `VM component inputs changed while the build was running`
while saving its component cache. Its authenticated job log must identify that
failure, its build and publication reports must be complete, and its actual
disk metadata must prove the original cloud checksum snapshot. Recovery checks
every VM artifact against NGC before publishing anything and records the failed
job and evidence in `component_recoveries`. All other component jobs must have
succeeded. Missing artifacts, incomplete builds, other failure causes,
cancellations, and partial publications remain ineligible.

Native image aliases may themselves contain a single-platform OCI index.
Assembly verifies its sole child and actual image configuration before joining
the architectures. `architecture_sources` records the verified child manifest;
`architecture_build_sources` retains the original worker artifact digest.

### Publish selected components

Leaving all six component checkboxes checked retains the full publication
behavior. Uncheck the components to inherit from a base bundle; at least one
checkbox must remain checked. A partial publication
starts from a completed base bundle, replaces only the selected components,
and publishes a new complete bundle manifest. Unselected build jobs are skipped.
The scope names describe publication groups rather than individual deployment
task names:

| Selection | Published from the selected source |
| --- | --- |
| `launch-layer` | All 16 CSC/DH service images, including the VMaaS controllers, and Launch Layer charts and dependencies. |
| `vmaas` | The shared Launch Layer service images and charts, plus the VMaaS charts and dependencies. |
| `exchange` | Exchange application images and charts. |
| `nico` | NICo and VM-support images across applicable source profiles, NICo/DPF charts, and the six provisioned NICo VM disks and runtime. Includes the native AMD64 prerequisite job. |
| `rms` | AMD64 and ARM64 simulator and RMS test images across applicable profiles, plus RMS charts. |
| `vmctl` | Both architectures' vmctl executables, device packages, helpers, firmware, native QEMU runtimes, and standalone blank-disk artifacts. |

After establishing a compatible full bundle, update Launch Layer using the
latest successful bundle as the base:

```bash
gh workflow run dante-dsx-bundle.yml --repo NVIDIA/dante --ref main \
  -f source_ref=main -f tag=bundle-2.0.14 \
  -f launch_layer=true -f vmaas=false -f exchange=false \
  -f nico=false -f rms=false -f vmctl=false -f base_bundle=latest
```

Or republish Launch Layer and vmctl together using an explicit base and its
known-compatible publisher source:

```bash
gh workflow run dante-dsx-bundle.yml --repo NVIDIA/dante --ref main \
  -f source_ref=69af3be7d9a0b0e310f66b43dd0dc3e5a82e636c -f tag=bundle-2.0.15 \
  -f launch_layer=true -f vmaas=false -f exchange=false \
  -f nico=false -f rms=false -f vmctl=true -f base_bundle=bundle-2.0.13
```

In GitHub's **Run workflow** form, each component is a separate checkbox.
All are checked by default. For example, leave only `launch_layer` and `nico`
checked to update those two scopes. VMaaS shares Launch Layer services, so
checking `vmaas` also publishes those shared images and charts even if
`launch_layer` is unchecked. CLI and API callers should explicitly set each
unselected checkbox to `false`; omitted inputs retain their checked defaults.
The earlier comma-separated `components` dispatch input is replaced by these
boolean inputs. All six checked is recorded as `all` in the publication plan;
partial plans retain the existing component scope names shown above.
Selecting a component does not force a cold rebuild: verified canonical
artifacts remain reusable. `source_ref` supplies the checked-in source pins
for selected components; `latest` selects the **base bundle**, not newer
upstream component releases.

`latest` searches successful runs of this workflow, newest run first, for a
complete schema-2 or schema-3 manifest in the selected NGC repository. It can use runs
from any workflow branch. Missing or expired GitHub report artifacts and
other destinations are skipped. If discovery finds no eligible report, use
an exact tag; registry bundles remain usable after their GitHub reports expire.
Authentication, network, and malformed-manifest errors stop discovery rather
than silently choosing an older candidate.

Preparation resolves the base tag to an immutable NGC manifest digest and
reserves it with the component selection, publisher commit, and tooling commit.
Retries use that reserved base even if a newer successful bundle appears.
Changing the base, component selection, or source/tooling requires a new tag.

Inherited application images and chart packages retain their exact references
and digests. Inherited vmctl and VM disk/cache artifacts receive aliases under
the new tag, pointing to the same verified OCI content; no disks or executables
are rebuilt for that operation. A partial bundle can therefore contain chart
and image versions bearing older bundle suffixes. Consume the exact references
in its manifest. The manifest records the base digest and per-component producer
provenance, including when partial bundles are composed repeatedly.

Before publication, source compatibility checks reject changes to the recipes,
helper inputs, and artifact interfaces of inherited VM components. The error
identifies the additional `nico` or `vmctl` scope required, or users can choose
`all`. Alternatively, select a source commit compatible with the base. Changes
to the selected vmctl CLI are allowed when the inherited NICo
disk contract remains unchanged. These conservative input checks do not replace
deployment testing of new component versions. Shared chart ownership is retained;
if an update would make a shared top-level chart selection ambiguous, select all
its owning components. Every inherited and newly published artifact is verified
before the new complete bundle is advertised.

The consolidated workflow gives each build job its own `timeout_minutes`
limit, defaulting to 1440 minutes (24 hours). Time spent in prerequisite or
parallel jobs does not reduce a later job's allowance. There is no shared
run-attempt deadline or cancellation monitor. Preparation and final assembly
keep their separate 15-minute and 30-minute limits.

Long shell stages stream their output and emit elapsed-time heartbeats.
GitHub job timeouts and manual cancellation still stop the stage's process
group; its wrapper forwards the cancellation signal and removes remaining
child processes. No GitHub API calls or extra cancellation permissions are
needed for this cleanup.

The publication runners are self-hosted. The 24-hour per-job maximum stays
within their [GitHub job limit](https://docs.github.com/en/actions/reference/limits)
and the [GITHUB_TOKEN lifetime](https://docs.github.com/en/actions/concepts/security/github_token).
If a GitHub-hosted runner is selected, GitHub's six-hour job limit still applies.

**Re-run failed jobs** reuses successful prerequisites and canonical NGC
artifacts, with a fresh timeout for each rerun job. Source/tooling pins and
the bundle reservation remain unchanged. A failed or cancelled publication
never creates a completed bundle manifest. The standalone image workflow
keeps its existing 600-minute default and the chart workflow its existing
120-minute limit. Source builds, downloads and registry throughput determine
actual completion time; shorter per-job limits remain available for targeted
or cached publications.

Use the same secrets and public-source access described above, and seed the
selected private images for both architectures first. Each runner must have
passwordless sudo and enough disk space for its builds. Registry credentials
are temporary and removed on exit. ORAS 1.3.4 handles both multi-platform images
and vmctl's custom OCI artifact formats. The two vmctl jobs do not install
services or change the runner's host QEMU installation.

The bundle contains:

- Every runnable container in `images-publish-all`: base, CI NICo and RMS
  release profiles, each with AMD64 and ARM64 leaves under one verified index.
  Cache identities include the pinned publisher, source inputs, image key and
  architecture. A new bundle tag reuses those leaves. The manifest retains both
  native leaf digests and the common index, including content-derived aliases
  required by DPF consumers.
- Every chart from `charts-inventory`, including the dependency closure and
  source variants. Chart names and `appVersion` remain unchanged. The suffix
  is part of the chart's semantic version, before build metadata:
  `1.2.3-demo-20261006+source.abc`. Vendored dependencies inside parent packages
  retain their original versions and constraints. Charts are repackaged
  deterministically and a conflicting existing name/version fails the run.
- Native vmctl device packages for amd64 and ARM64: legacy `mlx5` and
  `power_reset_controller`, plus `mlx5-direct` and `mlx5-uefi` when present in
  the selected source. These newer mlx5 variants embed the source's pinned
  iPXE ARM64 option ROM, which is also published separately with its license
  and source/checksum provenance. This ROM supports ARM64 guests; building its
  device package on amd64 does not add x86 EFI support.
- The selected source's DPF Go helpers and shared vmctl helpers, including
  `mlx5-control` and `mlx5-backend`, for both guest architectures; the matching
  native `vm` and `vm-library` executables; and native QEMU runtimes including
  the firmware shipped in the QEMU installation. These and the device/ROM
  packages use vmctl's original content-addressed cache keys plus suffixed OCI
  aliases.
- The five standalone blank-disk recipes: the legacy 128 GiB host and 12 GiB
  DPU disks, the 16 GiB DPF DPU disk, and the 20 GiB DPF host disks for both
  guest architectures. The amd64 job builds these with pinned Packer and QEMU
  disk tools; they do not boot guests or require KVM.

- Six NICo VM disks per host profile: `host-blank`, `host-os`, `dpu-target`,
  `dpu-os`, `fabric`, and `bmc-<host-architecture>`. Host, fabric and BMC disks
  match the selected native host. Both profiles share the same ARM64 DPU disk
  digests. Destinations use `nico-vm-<name>:v2-<host-architecture>-<bundle-tag>`
  (subject to the tag-length rules below). Build-input caches are reused first.
- Native DPF static PXE and installation-image containers, plus a verified
  runtime payload for each host architecture. CNI and DPU installer helpers
  inside the modeled DPU guests remain ARM64. Host-bound configuration,
  credentials and VM state are excluded. Runtime aliases preserve input hashes.

Externally supplied system/board firmware and the separate legacy generated
PXE family remain excluded; the modeled DPF PXE runtime is included. The
workflow provisions disk filesystems but does not deploy the NICo VM fleet.
Native QEMU itself does not require KVM to compile.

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

New publications use manifest schema 3. The final job requires both image
workers, charts, both vmctl jobs and both VM host jobs. Every host profile must
contain all six named VM disks, their build-cache aliases and its complete
runtime catalog. Missing or failed VM/runtime publication
prevents bundle completion. It verifies all reported registry digests and publishes the completed manifest at:

```text
nvcr.io/0494871591892252/devtech-core/dsx-bundles:<tag>
```

A failed run may have uploaded components and a reservation, but does not
publish a completed bundle. The manifest contains exact references, digests,
source commits, image profiles and exclusions. Component reports and the
completed manifest are also uploaded as Actions artifacts.

### Select a bundle for Dante

Dante's registry settings consume the exact references in the completed bundle
manifest. Keep the requested bundle tag unchanged; individual component tags
can include versions and build-input hashes. Install Python with PyYAML and
ORAS, and authenticate ORAS/Docker to NGC using your normal credential
mechanism. Run the current publication tools from a checkout containing this
directory, even when the bundle was published from an older source commit.
Fetch the completed bundle and verify its component digests:

```bash
DANTE_TOOLS="$PWD"
BUNDLE_REPOSITORY='nvcr.io/0494871591892252/devtech-core'
BUNDLE_TAG='bundle-1.0.3'
BUNDLE_MANIFEST='/absolute/path/workspace/bundle.json'
python3 "$DANTE_TOOLS/ci/dsx-publication/bundle.py" fetch \
  "$BUNDLE_REPOSITORY" "$BUNDLE_TAG" "$BUNDLE_MANIFEST"
```

Use a separate clean Dante worktree at the manifest's `publisher_commit`,
preserving your current checkout. Fetch that exact commit first if it is not
available locally:

```bash
PUBLISHER_COMMIT=$(python3 -c \
  'import json, sys; print(json.load(open(sys.argv[1]))["publisher_commit"])' \
  "$BUNDLE_MANIFEST")
BUNDLE_SOURCE='/absolute/path/pinned-dante'
git -C "$DANTE_TOOLS" worktree add --detach "$BUNDLE_SOURCE" "$PUBLISHER_COMMIT"
```

Generate the workspace from that source's templates and run a Dante binary or
container built from the compatible source. A clean source path does not make
an unrelated `latest` runtime image compatible. The deployment's upstream
source revisions must also match the selected profile's `source_revisions`.
The configurator checks known explicit source pins and does not rewrite them;
different NICo inputs can produce different DPF content hashes.

For a VM lifecycle, prefer the bundle's published vmctl executable over Dante's
default bundled executable. Verify the target host is Linux and determine its
architecture (`x86_64` is `amd64`; `aarch64` is `arm64`). The controller's
architecture may differ. This example requires a verified ARM64 target:

```bash
VMCTL_DIRECTORY='/absolute/path/bundle-vmctl'
python3 "$DANTE_TOOLS/ci/dsx-publication/fetch-vmctl.py" "$BUNDLE_MANIFEST" \
  --source "$BUNDLE_SOURCE" --architecture arm64 --output "$VMCTL_DIRECTORY"
```

The output must be a new directory outside the source checkout. It contains
`vm`, `vm-library`, and `selection.json`. The fetcher verifies the pinned OCI
manifest, config, compressed and uncompressed layer hashes, input key,
executable hashes, and ELF architecture without executing the downloaded files.

Select the image profile and top-level charts used by the deployment. A chart
name alone selects a unique variant compatible with that profile's source
inputs. Use `NAME=ORIGINAL_VERSION` for an explicit choice, preserving any
source build metadata. Multiple variants can exist; ambiguous choices fail.

```bash
python3 "$DANTE_TOOLS/ci/dsx-publication/configure-bundle.py" \
  "$BUNDLE_MANIFEST" /absolute/path/workspace/dante.yaml \
  --source "$BUNDLE_SOURCE" --profile ci-nico \
  --chart vault --vmctl-directory "$VMCTL_DIRECTORY" \
  --output /absolute/path/workspace/dante-bundle.yaml
```

The example selects Vault only. Repeat `--chart` for every required top-level
chart, or use existing explicit versions in
`global.chart_registry.charts`. Unselected descendants remain vendored in their
parent chart packages. Keep output beside the input to preserve relative paths;
for generated multi-file workspaces, apply the selection to every requested
workflow configuration and retain their canonical names after validation.

`--vmctl-directory` is optional. When supplied, the configurator rechecks its
receipt and file hashes before setting the VM prerequisite task's local binary
path and expected checksum. If Dante runs in Docker, mount that directory
read-only at the same absolute path inside the controller container, such as
`--mount "type=bind,src=$VMCTL_DIRECTORY,dst=$VMCTL_DIRECTORY,readonly"`.

For compatible publisher sources, the configurator also sets
`image_registry.artifact_tag`, selecting vmctl artifact aliases by their exact
build-input keys. Older sources that lack this field retain canonical vmctl
cache lookup, with an explicit warning. Host-specific QEMU keys include host
toolchain and package inputs, so a different host may still require a build.
Bundle selection is not an offline or no-build guarantee. The shared
[`use-ngc-bundle` skill](../../src/skills/dsx/use-ngc-bundle/SKILL.md) guides
agents through this flow for natural requests naming a bundle tag.

Schema 1 bundles remain readable, but they do not contain the six provisioned
VM images. For schema 2, the configurator projects `image_registry.vm_images`
as six immutable OCI digest references and the exact runtime cache selectors
when the deployment profile matches the VM build's NICo source revision.
Different profiles keep their own build path and receive a compatibility
notice; do not silently substitute disks built from another source. This
explicit disk selection also avoids a TCG-versus-KVM build-cache key mismatch.

Schema 3 additionally requires a deployment host architecture. Supply
`configure-bundle.py --architecture amd64` or `--architecture arm64`, or pass a
verified `--vmctl-directory` receipt from which it can determine the host.
Conflicting selections fail. The configurator selects that host's VM/runtime
profile while retaining shared multi-platform container references. Legacy
schema 2 VM selections support only ARM64 hosts.
