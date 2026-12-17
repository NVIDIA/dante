<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Deploy dsx-site Task

## Overview

`deploy-dsx-site` brings up a dsx-site simulator on the SSH target host. The
simulator has a VM topology, BMCs, DPF DPUs and one InfraSim rack. The host
must be arm64. Run `validate-dsx-site-host` first.

dsx-site runs on Ubuntu 24.04 (noble) only. Without the host container, the
host must run Ubuntu 24.04. With `host_container.enabled: true`, dsx-site runs
in an Ubuntu 24.04 container on an Ubuntu 24.04 or later host, and the deploy
refuses an older host before it starts the container. The
`host_prerequisites` stage reads `ID` and `VERSION_CODENAME` from
`/etc/os-release` and installs the package locks `ubuntu-outer-noble.packages`
and `ubuntu-outer-baremetal-noble.packages` from the dated
`ubuntu_snapshot_url` snapshot `outer_noble` (`package-snapshots.json`). The
`apparmor` package in
the lock provides the AppArmor 4.0 policy ABI. The stage fails on other
releases, Ubuntu 22.04 included, and on other distributions with an Ubuntu
codename, before it changes the apt sources.

The task does these steps:

1. Stage the embedded dsx-site assets and the inputs under `work_dir`.
2. If `host_container.enabled` is `true`, build the host container image when
   it is missing and start the container.
3. Run `dsx-site.sh` as root with the selected `stages`.

The host BMCs force a Redfish `GracefulRestart` that their host does not
complete in 4 minutes, for example when the host waits at its UEFI shell
after a failed network boot. The DPU BMCs do not.

The host BMCs are bmc-mock BMCs. csc-host's BMC uses the `supermicro_x13`
profile, as a production CSC is a Supermicro X13 rack server. Its system,
manager and chassis IDs are `1`, its chassis reports the host's serial, and its
configuration drive is a USB stick beside the OS CD, so a Supermicro
reinstall flow can boot the OS CD as `UsbCd`. The DHS and data hall host BMCs
use the `hpe_proliant_dl380a_gen11` profile. Their configuration drive is a
CD.

Some stages write a marker keyed by the asset SHA-256. A later run with the
same assets skips the work of these stages. The `acceptance` stage marks the
bring-up as complete.

The log gives the duration in seconds of each stage and of each site script
that the `topology`, `acceptance` and `health` stages run. The scripts that do
the same work on each guest, BMC or address do it for up to 8 of them at the
same time. Each line of their output starts with the name of its guest, BMC or
address.

The `acceptance` stage makes the site usable and publishes its access. It
does not check the site. `validate-dsx-site` checks it: run that task after
this one, as the `deploy-dsx-os-sim` workflow does. A `deploy-dsx-site` run
without `validate-dsx-site` runs no site checks.

The default stage list `all` runs these stages in order:

1. `baremetal_host`
2. `host_prerequisites`
3. `credentials`
4. `source`
5. `tools_and_runtime`
6. `baremetal_el2`
7. `native_el2`
8. `images`
9. `dante_topology_images`
10. `tpm_ca`
11. `topology`
12. `rack`
13. `acceptance`

Large artifacts come from the OCI repository in `registry`. If the registry
reports that an artifact does not exist, the host builds it. Any other
registry failure stops the run. With `artifact_publish: true`, the host pushes
the artifacts that it builds. The InfraSim (formerly StratumSim) source is
not public yet. If the registry does not have its image, set
`stratum_repository`, and `stratum_git_token` when the repository needs
credentials.

Every exact Ubuntu and Debian package version that the deploy installs or
downloads comes from a dated snapshot (`ubuntu_snapshot_url`,
`debian_snapshot_url`), not from a live archive. The live archive keeps only
the newest version of a package, so an exact version stops installing after
the next update. A pinned version resolves only in a snapshot from when it was
current, so each snapshot moves with its pins.

The snapshot dates are in one place, `package-snapshots.json` in the
dsx-site assets, by name:

| Name | Pinned packages |
| --- | --- |
| `outer_noble` | The host (`ubuntu-outer*-noble.packages`) |
| `guest_noble` | The BMC and DPU images (`ubuntu-bmc.packages`, `ubuntu-dpu.packages`) |
| `guest_jammy` | The node image (`ubuntu-node.packages`) |
| `debian_trixie` | The DPU router image (`debian-router.packages`) and the arm64 iPXE package |
| `edk2` | The VMaaS worker's edk2 package (`vmaas-worker-kvm.lock.json`) |
| `infrasim_builder` | The builder image of the InfraSim lock's commit |

The `package_snapshots` setting replaces a date by name, for example to test
a pin before it moves. The InfraSim builder Dockerfile pins exact Ubuntu
versions itself. When the InfraSim lock moves to another commit, set
`infrasim_builder` to that commit's commit time: the builder's pins are
current then. The builder build gets the apt sources of the snapshot for the
release of its base image, and the host's CA certificates for the HTTPS
snapshot service, in every step. A base image that is not an Ubuntu release
keeps its own sources, with a warning. An `infrasim_commit` build uses the
`infrasim_builder` date of `package_snapshots` when it is set, else the apt
sources of its base image. The RShim package comes from its versioned DOCA
repository path, checked by its SHA-256.

Two settings, off by default, give the rack the behaviour that NICo 2.5 and
later expect and earlier NICo cannot handle. Turn them on for a site that runs
NICo 2.5 or later.

- `nvos_password_expired: true` starts the InfraSim switches (NVOS) with an
  expired factory `admin` password, as switches come from the factory. An SSH
  login as `admin` with the factory password gets the password-change
  dialogue, and the shell opens only after a new password is set. The new
  password stays until the InfraSim container restarts. NICo 2.5 rotates it;
  earlier NICo cannot log in.
- `lite_on_power_shelves: true` loads the Vera Rubin power shelves of the
  rack as InfraSim's Lite-On shelf type,
  `vera-rubin-power-shelf-110kw-liteon` with PMC firmware 2.3.4: a Lite-On
  BMC with no Systems and six power supplies, which NICo 2.5 ingests as power
  shelves. Off, the shelves load as InfraSim's Delta shelf type,
  `vera-rubin-power-shelf-110kw-delta` with PMC firmware 3.3.8, which NICo 2.4
  and later ingest by its manufacturer. InfraSim's generic
  `vera-rubin-power-shelf-110kw` serves no Systems either, and NICo 2.4
  does not ingest it. Both vendor types are in InfraSim from commit
  `15c39cfc9444b3fbcfc447322143f9c96ccfcf64`: an older `infrasim_commit`
  fails the rack's configuration load.

A deploy on a host where the rack's InfraSim container already exists
keeps that container and its settings: change them on a fresh deploy.

To build from other source commits, set `vmctl_revision`,
`vmctl_library_revision` or `infrasim_commit`. Each value is empty or a full
40-character lowercase commit SHA. The task rejects other values before any
task of the workflow runs. When the clone of vmctl or vmctl-library does not
have the commit, for example a pull request head, the task fetches the commit
by its SHA. The repository must allow this, as GitHub does.

A vmctl commit with request-scoped recovery can leave a power-on that a BMC
requested accepted but not carried out: the BMCs' own power-state reads keep
cancelling the VM daemon's background launch. For such a commit the site
installs a workaround, the `dsx-site-pending-boot-replay` timer. Every 20
seconds it reads the site's hosts and DPUs with one `vm inspect`. A machine
that is stopped with the same accepted boot on two passes gets one
`vm start`, which replays that boot; each boot gets at most three. A machine
that was powered off without a pending boot is never started. The dsx-site
pin is such a commit, so a site on the pins gets the timer.

A pin keeps its catalog tag. A set commit that differs from the pin appears
in full in the catalog tags of these artifacts:

- The VM source. Its tag names the vmctl and vmctl-library commits. A pinned
  build also includes its expected VM source archive SHA-256 in the catalog
  tag and local cache filename, so a recipe change can select a new archive
  with the same commits.
- The mlx5 option ROM and the RShim loader.
- The InfraSim image. The image name also contains the full commit. The load
  does not compare this image with the archive digest and image ID of the lock.

The native QEMU tag is the build ID that the selected vmctl reports. The
reference digests in the dsx-site locks apply to the builds of the pins. The
deploy does not compare a build from another commit with them.

When the vmctl or vmctl-library commit differs from the previous run on the
host, the stages that build from the VM source run again. If guests of the
simulator run on the host, the deploy stops before its first stage. Run
`destroy-dsx-site` first. This also applies without the settings: the first
run records the commits in `markers/vm-source`. After a DANTE update that
changes a vmctl or vmctl-library pin, a deploy on a host with running guests
stops and asks for `destroy-dsx-site`. Earlier DANTE versions continued in
this case. The `source` stage does not patch the VM source. It stops when
the source lacks a vmctl feature that the site uses, for example the BMC shim
forms of vmctl #330.

## Host KSM

`host_ksm: true` turns Linux KSM (kernel same-page merging) on for the host.
The guests of the site hold many identical memory pages. QEMU marks guest
memory as mergeable, and KSM keeps one copy of each identical page. The host
gets memory back and spends CPU time on the KSM scanner. The default is
`false`: the deploy then changes neither the KSM settings of the host nor the
stack of the site.

With `host_ksm: true`, the deploy does these steps:

1. The `topology` stage adds `memory_merge: false` to each guest of the
   stack that asks for `virtualization=on`. In the site this is `dh-host`,
   the VMaaS worker. vmctl then starts that guest's QEMU with
   `mem-merge=off`. The stack is otherwise the same. The setting is
   vmctl's: with a `vmctl_revision` that names a commit without it, the
   stage stops.
2. The `acceptance` stage sets `pages_to_scan` to
   5000 and `sleep_millisecs` to 20 in `/sys/kernel/mm/ksm`, and then sets
   `run` to 1.

A guest with nested virtualization must stay out of KSM. Each page that KSM
merges in such a guest makes KVM unmap the nested stage-2 tables of the
guest. The scanner then stalls while it holds the KSM lock, and a later
write to `run` blocks behind it. The memory of an excluded guest is not
merged.

The KSM step does not fail the deploy. It leaves KSM as it was, and logs the
reason, in these cases:

- The kernel of the host has no KSM (`/sys/kernel/mm/ksm` is missing).
- A running QEMU asks for `virtualization=on` without `mem-merge=off`. The
  check covers every QEMU process that the step can see, also guests that
  do not belong to the site.
- The step finds no running QEMU to check.
- KSM is already on. The step then does not change its settings.
- A write to `/sys/kernel/mm/ksm` fails.

A guest takes `mem-merge=off` when its stack starts. On a host where the
site already runs, a deploy with a changed `host_ksm` does not restart the
guests: run `destroy-dsx-site`, then deploy again. KSM is a setting of the
whole host. `destroy-dsx-site` sets `run` to 0 when this simulator turned
KSM on.

These results come from an earlier build of this site on one arm64 host with
a Linux 7.0 kernel, with the site software deployed and its test suites run:

- KSM merged about 74 GiB to 81 GiB of guest memory into about 11 GiB.
  Without KSM, the guests held about 193 GiB.
- Two full runs with KSM on passed with the same test results as runs
  without KSM.
- With `dh-host` mergeable, the scanner stalled, and a write to `run` blocked
  for more than 20 minutes.

These points are not measured:

- A site that this DANTE version deploys with `host_ksm: true`.
- The CPU time of the scanner during a full run.
- A run with KSM and a run without KSM on the same host at the same time.
- A host that is short of memory.
- `host_ksm` together with `host_container.enabled`.

## Host memory headroom

`host_memory_headroom` keeps a free-memory reserve on the host. It is on by
default. With `host_memory_headroom: false`, the deploy changes neither the
memory settings of the host nor its page cache.

The problem that the setting solves:

- A guest disk that QEMU opens with the default (writeback) cache sends each
  write of the guest through the page cache of the host. In the site, the
  data volume of csc-host is such a disk. With `csc_host_os: nvke`, csc-host
  keeps its Kubernetes data on this volume.
- The page cache can then grow until the host has almost no free memory.
- A guest that touches much new memory at that time waits on the host at each
  fault, for reclaim and for page migration. `dh-host`, the VMaaS worker,
  runs nested virtualization and installs packages when it joins. Its kernel
  then reports soft lockups and RCU stalls, and the install times out.

With the setting on, the deploy does these steps:

1. Before the `topology` stage starts the guests, it records the current
   values of `vm.min_free_kbytes` and `vm.watermark_scale_factor` in a
   marker. A later deploy keeps the first record.
2. It sets `vm.min_free_kbytes` to 3% of the memory of the host, at most
   8 GiB. When the host already has a larger value, it keeps that value.
3. It sets `vm.watermark_scale_factor` to 200. Background reclaim then
   starts earlier and frees page cache before the guests need the memory.
4. It drops the clean page cache (`vm.drop_caches` 1). Guest memory and dirty
   data stay as they are.
5. The `acceptance` stage drops the clean page cache
   again. The deploy itself fills the cache with image builds and imports.

The deploy fails when the host does not take the values or they do not read
back as set. These are settings of the whole host. `destroy-dsx-site`
restores the recorded values, except a value that another owner changed after
the deploy.

On a host with 376 GiB of memory, the reserve is 8 GiB. When the page cache
grows again, background reclaim keeps about 15 GiB to 23 GiB free, which the
guests cannot use as page cache. The setting does not allocate memory and does
not limit the guests.

These results come from builds of this site on arm64 hosts with 376 GiB of
memory and `csc_host_os: nvke`. In the full runs, the settings were applied
manually before the workflow started. In the Linux 6.18 test, they were
applied manually to the running site.

- Without the settings, the page cache of the host grew to about 110 GiB to
  146 GiB, and free memory fell to less than 1 GiB. `dh-host` reported 10 to
  more than 300 soft lockups while it installed its packages, and the VMaaS
  stage failed. This happened with a Linux 6.18 kernel and with a Linux 7.0
  kernel.
- With the settings, on a Linux 7.0 host, the page cache grew again to about
  93 GiB after the `acceptance` stage. During the VMaaS stage, background
  reclaim kept 15 GiB to 18 GiB free, the host had no memory pressure stalls,
  and the stage passed.
- With the settings, on the Linux 6.18 host, the VMaaS stage ran soon after a
  page cache drop, and free memory stayed above 100 GiB. `dh-host` reported no
  soft lockups, its largest package installed in 43 seconds instead of
  15 minutes, and the VMaaS stage passed.
- Two full runs with the settings passed every stage and their VMaaS test
  suites.

A deploy of this site with the setting on, on a fresh host with a Linux 7.0
kernel, set and recorded the values before the guests started. Its health
check passed.

These points are not measured:

- `host_memory_headroom` together with `host_container.enabled`.
- A host with less than 376 GiB of memory.
- The effect of the reserve, the reclaim setting and the page cache drops one
  at a time.

## Role stack start

The `topology` stage starts the site in role stacks: `csc`, `dhs`, `dh`,
`dh2`, `dh3` and the fabric stack. The stage starts all stacks together. The
fabric stack starts a few seconds earlier: the router of the fabric stack
shares the uplink networks of the data hall DPUs, and the other stacks start
when those networks run. Each stack writes its own log,
`stack-up-<stack>.log`, in the `dsx-site-phases` directory of the VM state.
The stage waits for all stacks and fails when one of them fails. It prints the
log of each stack when that stack is done.

When the machine configuration of a stack changed (for example a new image),
the stage removes that stack and starts it again.

The supported hosts are arm64 hosts that run KVM directly, with
`kvm-arm.mode=nested` (see `validate-dsx-site-host`).

Parallel start does not change the memory that the guests use when they run,
but more guests touch new memory at the same time. `host_memory_headroom` sets
its reserve before the first stack starts.

## Site NTP server

`site_ntp_server: true` serves the simulator host's clock to the site over NTP.
It is for machines of the site that have no clock of their own at boot, such
as a BMC that runs vendor firmware and comes up at its firmware's build date.
The site's simulated BMCs take their time from the host and do not need it.

A site with stock DPU BMC firmware (`stock_dpu_bmc.units`) needs it: that
firmware has no clock of its own at boot and comes up at its build date. Such
a deploy turns the server on by itself. NICo's `ntp_servers` in the site
configuration must then name the admin gateways so that NICo sets them on
each BMC.

With `site_ntp_server: true`, the topology stage does these steps after the
host has its gateway addresses and before the BMC services start:

1. Stop and disable the distribution's `chrony.service`, which would take the
   NTP port on every address.
2. Start one `chronyd` for each gateway address the host owns on the site's
   admin and OOB networks (`10.44.0.1`, `10.44.1.1`, `10.45.0.1`,
   `10.45.1.1`), as `dsx-site-ntp@<address>.service`.
3. Wait until each address answers on UDP port 123, and fail the stage
   otherwise.

Each server runs with `chronyd -x`, so it answers requests and never adjusts
the host's clock. It answers the site's own networks only (`10.44.0.0/15` and
`10.46.0.0/16`) and has no control socket. Its configuration is under
`/etc/chrony/dsx-site` and its PID files are under `/run/chrony`, the paths
that Ubuntu's AppArmor profile for `chronyd` allows.

The setting needs `chronyd` on the host. The host's package lock
(`ubuntu-outer-noble.packages`) installs `chrony` on every host, with or
without the setting.

The server does not configure its clients. A machine uses it only when
something names the gateways as its NTP servers. For BMCs that NICo manages,
set NICo's `ntp_servers` in the site configuration to the admin gateways.

`destroy-dsx-site` stops and removes the server.

## csc-host on the NVKE node OS

With `csc_host_os: nvke`, csc-host boots the NVKE node OS image, for a CSC spec
that bootstraps Kubernetes with nkectl. Every other VM boots the site's node
image. The default, `csc_host_os: ubuntu`, boots csc-host on the site's node
image too.

The `dante_topology_images` stage gets two more catalog artifacts. Each is
pulled from `registry` when it is there, and built on the host when it is not:

| Artifact | Build |
| --- | --- |
| `nvke-os-image` | The NVKE repository's own Packer recipe (`make -C os-image/packer os-image-non-fde`) at the commit, Ubuntu release, Kubernetes version and Packer release that `site/nvke/nvke-node-arm64.lock.json` pins. Packer runs the Ubuntu Server installer under KVM, and the node packages are built on the host first |
| `vmctl-image-nvke` | The `nvke-os-image` qcow2, booted once to add the vmctl guest contract (the first-boot hook, vsock SSH, the `vm` user and a baked SSH host key) and the CSC bootstrap tools that the lock pins by SHA-256: nerdctl (full archive, under `/opt/nkectl/nerdctl`), kind, kubectl, helm, clusterctl and oras (in `/usr/local/bin`) |

The NVKE image build needs Podman 4 or later. The host package lock installs
Podman 4.9 on Ubuntu 24.04, on the host and in the host container.

With the image, csc-host gets:

- The static management address `10.44.0.13/24` with the default route
  through `10.44.0.1`, instead of DHCP, and one netplan stanza for `admin0`.
- The node name `dsx-sim-csc`.
- Its LVM root grown to 256 GiB (see [csc-host's disks](#csc-hosts-disks)).
- Its data volume (`csc-host-data`), formatted once and mounted for
  `/var/lib/containerd`, `/var/lib/kubelet` and `/var/lib/etcd`.
- A kubelet drop-in that sets `--max-pods=220`.

Every step fails the deploy when it fails. The `health` stage of
`validate-dsx-site` checks csc-host's image, node name,
management address and default route, netplan, data volume, pod limit, TPM
and the NVKE agent package. `health` checks the OS that the site was deployed
with: the deploy records `csc_host_os: nvke` in `markers/csc-host-os`.

A deploy with another `csc_host_os` than the previous deploy on the host runs
the `dante_topology_images` and `topology` stages again. If guests of the
simulator run, the deploy stops before its first stage. Run
`destroy-dsx-site` first.

### csc-host's disks

csc-host's root disk and its data volume (`csc-host-data`) are NVMe, like a
production CSC's; vmctl's config drive stays virtio. `csc-host-data` is
512 GiB (it was 200 GiB), so that it stays larger than the root: the CSC OS
installer images the smallest disk. `grow-dsx-csc-root.sh` refuses a
`DSX_CSC_ROOT_GIB` that is not smaller than the data disk.

QEMU's NVMe controller cannot grow a disk while the guest runs. So on every
fresh deploy, with either `csc_host_os`, the `topology` stage stops csc-host,
grows its root image offline (`qemu-img resize`) to 256 GiB, starts it again
and then grows the file system. This adds one csc-host restart to the
bring-up: the time csc-host takes to shut down, then up to 5 minutes of
waiting for it to answer `vm shell` again (usually a minute or two). A later
deploy that finds the root grown does not restart csc-host. If the resize or
the start fails, the script starts csc-host again, and the next deploy starts
a csc-host that it finds stopped.

A site built before this change must be removed with `destroy-dsx-site`
before the next deploy: vmctl does not change the size of an existing stack
volume (its `stack up` fails with `stack volume size changed`), and the root
and data disks move to another controller.

### Reimaging csc-host through its BMC

A bring-up can reinstall csc-host through its BMC, as on a production CSC.
The DSX bring-up spec turns this on with dsx-ansible-collections'
`cscHostAutoImage` setting; it is off unless the spec sets it. The reimage
mounts two images as virtual media on csc-host's BMC, both release artifacts
of the CSC OS (dsx-csc-os):

- The OS installer ISO, built from the NVKE node image's qcow2, about
  4.4 GiB.
- The Config ISO (NoCloud, labelled `CIDATA`), built for each site, a few
  MiB. It carries the site's addresses and the public half of an SSH key for
  the `vm` account.

For reimaging, select a vmctl revision with large virtual media support
(NVIDIA/vmctl#377) and in-band IPMI (NVIDIA/vmctl#391), and its compatible
vmctl-library revision. The default pin predates these changes. Older
versions keep their original configuration for ordinary deployments; they
cannot import the full installer. On supported versions DANTE sets an
8 GiB upload limit and a 15-minute import timeout.

The final IPMI check also requires the csc-host stack to attach an IPMI
device and the installed OS to provide `ipmitool`. This stack does not
attach the device yet; a vmctl override alone is not sufficient.

Nothing in DANTE runs the reimage or calls the script below by itself. The
bring-up's reimage step runs `site/reimage-dsx-csc-host.sh` from the staged
assets, on the site host, around the BMC reset:

- `prepare`, before the reset: detaches vmctl's config drive from csc-host,
  which restarts once on its OS. The drive is a second file system labelled
  `CIDATA`, and the installed OS could take it for the Config ISO. A retry
  after an interrupted run starts a csc-host that it finds stopped.
- `adopt KEY`, after the reimage. `KEY` is the private half of the `vm` key
  that the bring-up put in the Config ISO: the reinstalled OS authorizes only
  that key. With it, `adopt` authorizes vmctl's guest key for `vm`, serves
  SSH on the vsock for `vm shell`, and trusts the new host key in vm's
  managed known_hosts. Then it grows the LVM root, mounts the data volume and
  sets the pod limit, as the deploy does for the NVKE node image.

After verifying the installed OS, the caller should eject the installer
through the BMC. Otherwise the BMC fetches it again on later power-ons.
The helper does not own the BMC session or its media.

`adopt` is an exception to the site's strict host key checking. The
reinstalled OS has new host keys that nothing knows yet, so its first SSH
connection uses `StrictHostKeyChecking=accept-new` with an empty, temporary
known_hosts file. Over the same session it reads the OS's host key file and
trusts the key only if it matches the key that the SSH server presented. That
is acceptable only because the site-admin network is the simulator's own,
between the site host and csc-host.

On a reimaged csc-host, the `health` stage checks what `adopt` set up:
`vm shell`, the management address, the root size, the data volume and the
pod limit. The checks of the NVKE image itself (its name, the node name, the
default route, netplan, TPM and the NVKE agent) are the bring-up's. The DHCP
hand-off leaves a reimaged csc-host alone: it keeps the Config ISO's static
addresses.

## Parameters

| Parameter | Type | Default | Required | Description |
|---|---|---|---|---|
| `skip` | boolean | `false` | No | Skip the dsx-site bring-up |
| `stages` | list of strings | `[]` (`all`) | No | Stages to run, in order. Empty runs every stage of `all` |
| `work_dir` | string | `/var/lib/dsx-site` | No | Host directory for the simulator state, the catalog cache, the outputs, the staged assets and the inputs |
| `operator` | string | `ubuntu` | No | Existing non-root host user that owns the VM daemon and the guests. Must be ubuntu when host_container.enabled is true |
| `host_kind` | string | `host` | No | `host` for an ordinary machine. `container` for a privileged systemd container whose large data must be under `work_dir`. An enabled host container sets `container` |
| `registry` | string | `""` | No | OCI repository prefix for dsx-site artifacts, for example `registry.example.com/team/dsx-site`. Empty builds every artifact on the host |
| `registry_user` | string | `""` | No | Registry user name. Environment alias `DSX_SITE_REGISTRY_USER` |
| `registry_token` | string (secret) | `""` | No | Registry token or password. Environment alias `DSX_SITE_REGISTRY_TOKEN` |
| `registry_tls_verify` | boolean | `true` | No | Verify the TLS certificate of the registry. Set `false` for a local plain-HTTP registry |
| `artifact_publish` | boolean | `false` | No | Push the artifacts that this run builds to `registry` |
| `git_token` | string (secret) | `""` | No | HTTPS token for private source repositories that a build needs. Environment alias `DSX_SITE_GIT_TOKEN` |
| `stratum_repository` | string | `""` | Only to build the InfraSim image | InfraSim (formerly StratumSim) source repository (HTTPS). Required when the registry does not have the InfraSim image; the build uses `infrasim_commit`, or the commit in the dsx-site InfraSim lock |
| `stratum_git_token` | string (secret) | `""` | No | HTTPS token that can read the InfraSim repository and its private Cargo dependencies. Necessary only if the registry does not have the InfraSim image. Environment alias `DSX_SITE_STRATUM_GIT_TOKEN` |
| `ubuntu_snapshot_url` | string | `https://snapshot.ubuntu.com/ubuntu` | No | Ubuntu snapshot service base URL: the source of every pinned Ubuntu package (the host, the guest images, the InfraSim builder image and the VMaaS worker's edk2) |
| `ubuntu_archive_url` | string | `http://archive.ubuntu.com/ubuntu` | No | Not used: every pinned Ubuntu package comes from `ubuntu_snapshot_url`. Accepted for existing configurations |
| `ubuntu_ports_url` | string | `http://ports.ubuntu.com/ubuntu-ports` | No | Not used: every pinned Ubuntu package comes from `ubuntu_snapshot_url`. Accepted for existing configurations |
| `debian_url` | string | `http://deb.debian.org/debian` | No | Debian archive base URL (the BMC container build) |
| `debian_snapshot_url` | string | `https://snapshot.debian.org/archive/debian` | No | Debian snapshot service base URL (the DPU router image and the arm64 iPXE package) |
| `infra_controller_archive_url` | string | `https://github.com/dsx-ai-factory/infra-controller/archive` | No | Base URL of infra-controller source archives (`<url>/<commit>.tar.gz`) for the BMC container build |
| `goproxy` | string | `https://proxy.golang.org` | No | Go module proxy for the Go toolchain and the Go builds |
| `cloud_image_url` | string | `https://cloud-images.ubuntu.com/releases/jammy/release-20261020/ubuntu-22.04-server-cloudimg-arm64.img` | No | Ubuntu 22.04 arm64 cloud image (qcow2) for the guest images |
| `cloud_image_sha256` | string | `e720ae083f93baae47ac9b76a096243fe1027f60998cf1127a47a74c880f64ed` | No | SHA-256 of `cloud_image_url` |
| `vmctl_repository` | string | `https://github.com/NVIDIA/vmctl.git` | No | vmctl source repository |
| `vmctl_library_repository` | string | `https://github.com/NVIDIA/vmctl-library.git` | No | vmctl-library source repository |
| `vmctl_revision` | string | `""` | No | Full 40-character lowercase commit SHA of `vmctl_repository` for the VM source. Empty uses the dsx-site pin |
| `vmctl_library_revision` | string | `""` | No | Full 40-character lowercase commit SHA of `vmctl_library_repository` for the device models. Empty uses the dsx-site pin |
| `infrasim_commit` | string | `""` | No | Full 40-character lowercase commit SHA of `stratum_repository` for the InfraSim image. Empty uses the commit in the dsx-site InfraSim lock |
| `package_snapshots` | map of string | `{}` | No | Dated Ubuntu and Debian snapshots (`YYYYMMDDTHHMMSSZ`) that the pinned packages come from, by name: `outer_noble`, `guest_noble`, `guest_jammy`, `debian_trixie`, `edk2`, `infrasim_builder`. A name that is not set uses the dsx-site default (`package-snapshots.json`). A date must hold the pinned versions |
| `redfish_password` | string (secret) | `""` | No | 64 hexadecimal characters for the site BMCs. Empty generates one password for each simulator. Environment alias `DSX_SITE_REDFISH_PASSWORD` |
| `tpm_ca_key_file` | path | `""` | No | TPM manufacturer CA signing key (PEM). Used only with `tpm_ca_cert_file`; otherwise the simulator makes its own CA |
| `tpm_ca_cert_file` | path | `""` | No | TPM manufacturer CA certificate (PEM) that matches `tpm_ca_key_file`. The CA signs the EK and platform certificates of the hosts |
| `host_ksm` | boolean | `false` | No | Turn Linux KSM (kernel same-page merging) on for the host after the site is accepted, and start the guests that use nested virtualization with `mem-merge=off`. Takes effect on a fresh deploy |
| `host_memory_headroom` | boolean | `true` | No | Keep a free-memory reserve on the host for the guests' page faults: `vm.min_free_kbytes` at 3% of the host's memory (at most 8 GiB, never lowered) and `vm.watermark_scale_factor` 200, set before the guests start, with the clean page cache dropped. `destroy-dsx-site` restores the previous values. See [Host memory headroom](deploy-dsx-site.md#host-memory-headroom) |
| `site_ntp_server` | boolean | `false` | No | Serve the simulator host's clock over NTP on the site's admin and OOB gateways, for site machines without a clock of their own. Does not adjust the host's clock |
| `nvos_password_expired` | boolean | `false` | No | Start the InfraSim NVLink switches (NVOS) with an expired factory admin password, as switches come from the factory. NICo 2.5 and later rotate it; earlier NICo cannot log in. Takes effect on a fresh deploy |
| `lite_on_power_shelves` | boolean | `false` | No | Load the InfraSim Vera Rubin power shelves of the rack as InfraSim's Lite-On shelf type (`vera-rubin-power-shelf-110kw-liteon`, PMC firmware 2.3.4: a Lite-On BMC with no Systems and six power supplies), which NICo 2.5 and later ingest as power shelves. Off loads them as InfraSim's Delta shelf type (`vera-rubin-power-shelf-110kw-delta`, PMC firmware 3.3.8), which NICo 2.4 and later ingest by its manufacturer. Both types need InfraSim `15c39cfc` or later (`infrasim_commit`). Takes effect on a fresh deploy |
| `csc_host_os` | string | `ubuntu` | No | OS image of csc-host. `ubuntu`, the default, boots csc-host on the site's node image. `nvke` builds the NVKE node OS image from source and boots csc-host on it, for the nkectl CSC bootstrap. See [csc-host on the NVKE node OS](deploy-dsx-site.md#csc-host-on-the-nvke-node-os) |
| `nvke_repository` | string | `""` | No | NVKE source repository (HTTPS) for the `csc_host_os: nvke` image build. Empty uses the repository in the dsx-site NVKE lock. The URL must not contain a user name or token; set `git_token` instead. Not valid with `csc_host_os: ubuntu` |
| `host_container.enabled` | boolean | `false` | No | Run every dsx-site stage in a privileged Ubuntu 24.04 systemd container on the host |
| `host_container.name` | string | `dsx-site-host` | No | Container name on the host |
| `host_container.image` | string | `localhost/dsx-site-host:24.04` | No | Image tag that the host builds from the embedded `Containerfile` |
| `host_container.base_image` | string | `docker.io/library/ubuntu:24.04@sha256:168a88cc61bdd95c8f871e3903d4e0a525e340c2b28a70dadd6d1503ecc7c391` | No | Ubuntu 24.04 base image for the container build, pinned by digest |
| `stock_dpu_bmc.units` | list of strings | `[]` | No | DPF units (`dhs`, `dh`, `dh2`, `dh3`) whose DPU BMC runs stock BlueField-3 BMC firmware. Empty keeps every DPU BMC simulated |
| `stock_dpu_bmc.large_writes` | boolean | `true` | No | Use the 128 KiB USB RShim boot FIFO, the patched vendor RShim daemon and 128 KiB batched BFB downloads for faster BFB installs. They are put into the root filesystem of the BMC's boot flash, so they outlast a factory reset of the BMC. `false` keeps the vendor firmware unchanged |
| `stock_dpu_bmc.firmware_url` | string | `""` | With `units`, unless `firmware_file` or `firmware_host_file` is set | HTTPS URL of the BlueField-3 BMC firmware package (`bf3-bmc-fw.fwpkg`) that the simulator host downloads |
| `stock_dpu_bmc.firmware_sha256` | string | `b6f4c7009afd049614ab8ac041ea9bdc8fa046117b2ab507b77b655dd6149bee` | No | SHA-256 of the firmware package |
| `stock_dpu_bmc.firmware_file` | path | `""` | With `units`, unless `firmware_host_file` or `firmware_url` is set | Firmware package on the DANTE host, staged to the simulator host. Takes precedence over `firmware_url` |
| `stock_dpu_bmc.firmware_host_file` | string | `""` | With `units`, unless `firmware_file` or `firmware_url` is set | Firmware package that is already on the simulator host, as an absolute path there. Used when `firmware_file` is empty, before `firmware_url` |
| `stock_dpu_bmc.rshim_image` | string | `""` | No | Digest-pinned USB-capable RShim device package (`name@sha256:...`) for the stock units. Empty builds the RShim device from vmctl-library |
| `stock_dpu_bmc.uefi_version` | string | `""` | No | UEFI version the stock units report for their DPU. Empty uses the version of the stock BFB the site installs |
| `stock_dpu_bmc.bsp_version` | string | `""` | No | BSP version the stock units report for their DPU. Empty uses the version of the stock BFB the site installs |
| `stock_dpu_bmc.dpu_nvme_disk` | boolean | `false` | No | Attach the disk of each stock unit's DPU as NVMe instead of virtio, the storage a BFB installer selects without a `bf.cfg`. `false` keeps the virtio disk |
| `stock_dpu_bmc.board_power` | boolean | `false` | No | Give each stock unit vmctl-library's board power controller, with which its host BMC power cycles the host, the DPU and the DPU BMC together for an AC power cycle. `false` leaves the host BMC rejecting that cycle |

The target host comes from the workflow's `ssh` settings. Relative
`tpm_ca_key_file` and `tpm_ca_cert_file` paths resolve from the directory of
the workspace YAML. The four dsx-site tasks share the site parameters. Give
each task the same values. The example workspace uses a YAML anchor for them.

### Stock DPU BMC firmware

`stock_dpu_bmc.units` names the DPF units whose DPU BMC is vmctl's
`bluefield3-bmc` board booting the vendor BlueField-3 BMC firmware instead of
the simulated BMC. The unit's RShim becomes that BMC's USB RShim, a BlueField
FRU device answers the firmware's inventory requests, and the BMC keeps its
OOB NIC and MAC. The CSC's own DPU is not DPF-provisioned and always keeps the
simulated BMC. With no unit, the site is built exactly as without the setting.

The `stock_dpu_bmc` settings are for one deploy. The site records the units,
`large_writes`, the firmware SHA-256, the reported versions, and
`dpu_nvme_disk` and `board_power` when they are on. A later deploy
with the same settings resumes. A deploy with other settings runs the
`topology` stage again. If guests of the simulator run, the deploy stops
before its first stage. Run `destroy-dsx-site` first.

The setting needs the following:

- A VM source with the `bluefield3-bmc` board and the USB RShim. The dsx-site
  pins have them: a site with a unit named builds from the same pins and the
  same native-device lock as a site without one. A `vmctl_revision` or
  `vmctl_library_revision` that names another commit must have them too.
  The FRU device is vmctl-library's `bluefield-fru`:
  the vmctl-library commit must have it, in the form that serves its network
  inventory in areas sized to their text. The stage fails before it builds
  anything when the device is missing or still serves fixed 3200-byte areas,
  which the firmware does not read reliably.
- The firmware package `bf3-bmc-fw.fwpkg` of BF-26.04-8, from
  `stock_dpu_bmc.firmware_file`, `stock_dpu_bmc.firmware_host_file` or
  `stock_dpu_bmc.firmware_url`. The host
  verifies `stock_dpu_bmc.firmware_sha256` before it builds anything.
- `mkfs.jffs2`, `unsquashfs`, `qemu-img` and PyYAML on the simulator host
  (`mtd-utils`, `squashfs-tools`, `qemu-utils`, `python3-yaml`), and
  `mksquashfs` (`squashfs-tools`) with `large_writes`.
- The site NTP server. A deploy with a stock unit turns `site_ntp_server` on
  by itself, whatever the setting says. See [Site NTP server](#site-ntp-server).

No `vm shell` reaches stock firmware, so the host treats a stock unit's DPU BMC
differently from a simulated one:

| Step | Simulated DPU BMC | Stock DPU BMC |
| --- | --- | --- |
| Bootstrap address | Written into the guest over `vm shell` | Leased from the site's bootstrap DHCP by the BMC's MAC, on a 5 minute lease |
| Redfish service | Started over `vm shell` | Started by the firmware. The host waits for its TLS endpoint, up to `DSX_SITE_STOCK_DPU_BMC_BOOT_SECONDS` (default 1200) |
| TLS identity | Certificate read from the guest and compared with the endpoint | Certificate and key made by the host and put into the BMC's writable flash before its first boot; the endpoint must present that certificate |
| DHCP hand-off to NICo | Guest switched to DHCP over `vm shell` | Nothing. The short bootstrap lease makes the firmware ask NICo's DHCP within minutes |
| DPU's OOB port | Reserved a bootstrap address, which a DPU with no OS never asks for | Ignored by the bootstrap DHCP, so the DPU gets its OOB address from NICo only |
| Current address | The bootstrap address | Found by the BMC's MAC on its OOB network (`dsx-stock-dpu-bmc-address.sh`) |
| SSH host key rotation | Rotated over `vm shell` | Not touched |
| DPU's installed host key | Trusted by the DPU BMC proxy after its install | Read from the DPU's console by a timer (`dsx-site-dpu-host-key.timer`) |

The certificate the host makes is a stock BMC's identity only until DPF
provisions the unit's DPU. DPF then replaces the BMC's certificate with one
from its own certificate authority, named after the BMC's address. The host
cannot tell that certificate from another party's, so from then on
`dsx-redfish-curl.sh`, `capture-dsx-bmc-certificates.sh` and
`configure-dsx-bmc-auth.sh` refuse the BMC and say so. They never fall back to
an unverified connection. After provisioning, the BMC's state is NICo's and
DPF's to read. The health checks still pass: for a stock unit they only ask
for the Redfish service root, without a credential, and check that the
address is at the BMC's MAC.

A stock BMC answers for itself. The site's DPU BMC proxy gives such a unit no
listener, address translation, address follower or power follower, so DPF and
NICo reach the BMC at its own address and nothing on the simulator host is in
its TLS path. The proxy keeps serving the pinned BFB to DPF.

The host BMC of a stock unit rejects the AC power cycle of the tray (HPE
iLO's `AuxCycle`), which the host BMCs of the other units serve. A host BMC
answers that cycle on the assumption that something else cuts the DPU's power
while the host is off. The proxy's power follower does that for the units
behind the proxy. A stock unit is outside it, and its own follower is installed
in observe mode and changes nothing, so answering would report an AC power
cycle that never reached the DPU. A NICo decommission of a stock unit's host
therefore stops at the host power cycle. Serving the cycle there needs a real
power cut for the unit's DPU.

Set `stock_dpu_bmc.start_installed: true` to install the site's pinned stock BFB on
each selected DPU during initial site deployment. Each stock BMC streams the BFB
through RShim once using its virtual-board configuration. Deployment waits for
the installed disk to boot and for the guest's `bfup.service` to finish. The
default is false and leaves the DPU disk blank for provisioning.
The service that does this and its record of having started are in the BMC's
writable flash. A factory reset of the BMC erases both, so the BMC does not
install again over a DPU that has since been provisioned. With `large_writes`
the stream goes through the patched RShim daemon in the boot flash.

The installed OS asks for a lease on its OOB port as soon as it is up, which
with this setting is before NICo leases on that network. The site's bootstrap
DHCP therefore ignores the OOB MAC of every stock unit's DPU, with or without
this setting. A bootstrap lease lasts 12 hours and would outlive the hand-off,
while NICo gives the same address to another machine on the network. The DPU's
OS has no OOB address until the network is relayed to NICo; the deployment
reaches the DPU over `vm shell`, which does not use that network.

`stock_dpu_bmc.board_power: true` gives each stock unit that power cut:
vmctl-library's board power controller, one for the unit. Its management port
is a PCI device of the unit's host BMC, and its other three ports hold the
power of the host, the DPU and the DPU's BMC. The host BMC then serves iLO's
`AuxCycle` and a Redfish `FullPowerCycle` by powering all three off and on
again, in that order: the DPU's BMC first on the way up, the host last. As on
iLO, the BMC refuses an `AuxCycle` while the host is on. A request that repeats
one whose cycle is still running, or ended in the last minute, gets that
cycle's result and starts no second one. Another host power request the BMC
accepts in between, such as a forced power-off, ends that: the next cycle
request is a new cycle. Before the BMC starts or restarts the
host, it makes sure the DPU and its BMC are on. The cycle is answered when
vmctl has started the machines; the stock BMC firmware then needs minutes to
boot.

The setting needs a vmctl-library commit that has the device, and a vmctl commit
whose BMC shim has the board power commands and that scopes a device's power
requests to the caller and target. The dsx-site pins have all of these.
With `vmctl_revision` or `vmctl_library_revision` set, the commits named must
have them; the deploy checks the VM source and stops otherwise. The units behind
the proxy keep the settle time.

```yaml
stock_dpu_bmc:
  units: [dh3]
  firmware_host_file: /var/lib/dsx-site-inputs/bf3-bmc-fw.fwpkg
  board_power: true
```

The BMC installs the BFB that DPF's registry serves with DPF's `bf.cfg`
unchanged. The settings the virtual DPU board needs, which the proxy appends for
a simulated BMC, must therefore be in that `bf.cfg` already. Deploy writes them
as NICo's `[dpf]` `extra_bfcfg_parameters` to
`state/dpf-bfcfg-extra-parameters.toml` under the site root. Put that line into
the `[dpf]` table of the site config of each NICo before NICo starts:

```bash
python3 dpf-bfcfg/site-config-bfcfg.py apply carbide-api-site-config.toml \
  state/dpu-bmc-proxy-bfcfg-suffix.sh
```

The value holds the public SSH keys of this deployment's vmctl stacks, so it
exists only after the hardware stacks are up. One value serves every DPF unit
of both NICos, and a simulated unit installs correctly with it.

A BFB that reaches a stock BMC without a `bf.cfg` gets none of those settings.
NICo's own BFB install, which a managed-host decommission sends, is such a
request. The installer then selects its target by itself: an NVMe disk when the
board has one, otherwise an eMMC, which the virtual DPU does not have, so the
install fails and the DPU starts its previous OS. `stock_dpu_bmc.dpu_nvme_disk:
true` gives the DPU of each stock unit its disk on an NVMe controller. It needs
a vmctl with that controller, which the dsx-site pins have. DPF's
`bf.cfg` names the disk of the board it runs on, so the same value still serves
the units that keep the virtio disk. The setting changes the disk only: an OS
installed without a `bf.cfg` has none of the virtual board's other settings,
such as its OOB port name and its console.

```yaml
stock_dpu_bmc:
  units: [dh3]
  firmware_host_file: /var/lib/dsx-site-inputs/bf3-bmc-fw.fwpkg
  dpu_nvme_disk: true
```

NICo's native BFB install, which a decommission of a managed host runs, sends
the BMC a BFB with no `bf.cfg`. For that case a stock unit's RShim device
holds the same virtual-board settings as its `default_config` parameter: the
line `DSX_SITE_NATIVE_INSTALL=yes`, then the text of
`state/dpu-bmc-proxy-bfcfg-suffix.sh`, which is what the proxy installs with
for a simulated BMC. The device delivers it to the installer only when the BFB
carries no `bf.cfg` of its own, so a DPF install is unchanged. Deploy sets the
parameter in the stock units' role manifests after the hardware stacks first
start, because the text holds their SSH keys, and then starts those units'
stacks again. That restarts each stock unit's DPU BMC and DPU once, before the
host waits for the BMC's TLS endpoint.

The parameter needs a `vmctl_library_revision` whose RShim device has it.
Deploy looks for `default_config` in the device's source under
`devices/rshim`. With a revision that lacks it, or with
`stock_dpu_bmc.rshim_image`, deploy sets nothing, restarts nothing and logs
that a BFB without a `bf.cfg` is installed without the virtual board's
settings.

The site holds no credential for a stock BMC, because its factory account must
stay untouched for NICo's ingest. For such a unit the health and hardware
contract checks confirm that a Redfish service answers at the BMC's address and
MAC, and skip the checks that log in or reset the BMC.

Each stock DPU BMC uses the BlueField MCTP device to discover its DPU and read its boot state.
The site pins include the device and its matching vmctl runtime. Revision overrides
must provide compatible Core and vmctl-library versions with BlueField MCTP support.

The stock BMC has no power link to its DPU. For the stock units the site
installs `dsx-dpu-power-follow.service` on the simulator host, which watches
each unit's host. In the mode the site installs it in, it logs when a unit's
host is powered off and changes nothing.

## Example

```yaml
global:
  environment: noop
  block_on_exit: always
  visualizer:
    enabled: true
    host: 0.0.0.0
    port: 8888

ssh:
  ip_address: YOUR_DSX_SITE_HOST
  user: YOUR_REMOTE_USER
  ssh_key_path: /absolute/local/path/to/ssh-key

tasks:
  deploy-dsx-site:
    work_dir: /var/lib/dsx-site
    operator: ubuntu
    registry: registry.example.com/team/dsx-site
    host_container:
      enabled: true

workflows:
  deploy-dsx-site:
    - deploy-dsx-site
```

To turn KSM on for the host, add `host_ksm: true` to the task settings.

To leave the memory settings and the page cache of the host as they are, add
`host_memory_headroom: false` to the task settings.

To serve the host's clock to the site over NTP, add `site_ntp_server: true`
to the task settings.

To run only some stages, set `stages`, for example `stages: [topology,
acceptance]`.

When you run DANTE in Docker, publish the Visualizer port, for example
`-p 127.0.0.1:8888:8888`. The complete example workspace is
`docs/examples/dsx/dsx-os-sim/dante.yaml` at the repository root.

## Results

| Field | Description |
|---|---|
| `assets_sha256` | SHA-256 of the staged asset archive |
| `stages` | Stages that the task ran; `[all]` when `stages` is empty |
| `work_dir` | `work_dir` of the deployed simulator |
| `host_container` | Name of the host container that runs the simulator; empty when `host_container.enabled` is `false` |

In dry-run, the task records the staging, host container and script actions.
It does not connect to the host. `assets_sha256` is the real archive digest.
