# Devlab rack image provenance

The native Devlab workspace reads the `orchestration/blueprints/dsx/devlab/container/rack-configs/nvl72/equipment.yaml` for rack membership, identities and wiring. The bundled workshop uses those declarations to match live NICo inventory. The parallel vmctl workflow loads its own stack manifests and hardware specifications.

The role-image qualification covers the runner, builder inputs, system images,
device routes and software installed during bootstrap. A successful warm run
of the combined DSX runner qualifies the existing workshop. Qualifying the
independent runner requires a clean build and an isolated rack lifecycle.

NVLink switch trays expose their modeled tray index at
`GET /nvue_v1/platform/chassis-location` for RMS primary-switch selection.
The index starts at zero within each rack and follows the selected equipment's
label order. It is recorded in the tray's NVOS inventory during initialization.
Compute trays use the stock NVL72 rack placement: positions 11–18 and 28–37
in equipment label order. The upstream BMC model uses that placement to expose
the GPU NVLink topology that RMS reads. NVUE revision responses use the standard
`applied` state and support saving through `/nvue_v1/revision/applied`.
Compute and switch topology records share a stable numeric rack serial derived
from the selected rack label. GPU records include that chassis serial together
with their tray slot and index.

## Inputs traced in the existing workshop

| Component | Observed origin | Consequence for the independent build |
| --- | --- | --- |
| DSX orchestration runner | The combined container recipe builds the embedded VM CLI and copies it and the VM SSH helper into the final image. The assembled Go entry point imports the NICo VM package through the task registry and deployment stages. | Exclude the mixed recipe, its compiled runner and its assembled context. Inspect the actual transitive Go package list and embedded files of the new entry point. |
| Legacy DPF reference | The DPF reference README identifies vmctl revision `3e02290b264c34c56db73a82aeca632aeb782750` as the origin of its runtime, recipes and patches. | Obtain NICo and DPF source, charts and service images directly from their upstream projects. Exclude the reference tree from build, fixtures and recovery. |
| Host discovery userspace | The site's NICo revision is `d7f1b5b675cbad7c7630389ea555d3e214b1ee1e`. Its ARM64 mkosi profile produces `scout.squashfs`. The revision pins mkosi to `84af20892b61c8e177e391f997ded8b4cb5514f2`. | Verify the squashfs and Scout binary digests at build and import. The upstream unit passes a NICo machine-interface UUID and API URI. Scout reads hardware through Linux, including DMI serial attributes and network devices. An instance name or Linux machine ID alone cannot supply the discovery identity. |
| Existing Ethernet ToR | The observed ARM64 image fingerprint was `3eb8f44e7c913276a66987c7dd679061255f97cf67f53a6fdf4d91e68e0cd791`. Its image metadata names upstream Kubernetes SIGs kind `docker.io/kindest/node@sha256:7416a61b42b1662ca6ca89f02028ac133a309a2a30ba309614e8ec94d976dc5a`. FRR is configured during provisioning. | Resolve the fingerprint from the chosen profile. Preserve the working image and port assignments. A local source label alone does not establish the complete import chain. |
| Device endpoints | The current chassis helper uses the configured ToR image for the shelf, switch and companion containers. Its systemd TCP forwarders include a direct route to the simulator's runtime service. | Give each role a system image and a per-device Devlab backend address. Exercise public and backend listeners separately and trace who opens the upstream connection. |

The guestless netlink adapter, software datapath, device plugin, worker join,
management image and Go simulator compatibility code require individual source
history review before reuse. The existing workshop feature commit
(`1854a4b4edd164b9d33910a5411fa5ddab4818eb`) introduced multiple components
together. Its presence in Git history alone cannot establish independent origin.

## Pinned discovery source build

The Scout source builders in `orchestration/blueprints/dsx/devlab/container/rack/host-os/`
separate the original upstream Debian package from its discovery filesystem.
The filesystem builder invokes the selected NICo commit's original ARM64 mkosi
profile, with its pinned mkosi submodule and original postoutput hook. Its clean
context contains the builder recipe, entrypoint and digest-verified package.
The disposable mkosi container uses a fresh package cache and mounts only a new
output directory from the host.

A source-build proof at the site's pinned NICo revision produced these artifacts:

| Artifact | SHA-256 |
| --- | --- |
| ARM64 Scout Debian package | `344afba99e73fabb42dfc07efb7ed00d3f4dfd1f1734e9a0ba791073fefb2255` |
| Original Scout executable, matching the package and squashfs | `4c032f4444a5cce29d3fee5edd1a0bb62233a7ebbcfed04f00e6db2b19088f26` |
| Upstream `scout.squashfs` | `58de134f49deaa72abe8b7d77af3139519ce1aca6aaad6715686bf8cc3cdfd84` |

The build records its builder image, BuildKit inputs, package inventories and
immutable upstream revisions. These hashes identify a local source-build proof;
they are not published bundle references. container image conversion, per-host
identity, stock Scout registration and recovery remain separate qualification
steps. This filesystem and the separately allowlisted Devlab services image do
not establish a clean orchestration runner or provenance for the worker's
existing networking adaptations.

## Endpoint boot requirements

The endpoint base includes D-Bus and enables `dbus.socket` alongside
`systemd-networkd`. The route installer calls `networkctl`, which needs the
system bus. A running systemd PID 1 alone does not prove this dependency is
available: `systemctl` can use systemd's private bus while `networkctl` fails.
Wait for the system bus, networkd and the instance's IPv4 address before
configuring its socket listeners.

The first live shelf component proof exposed this missing dependency. The
corrected image booted with a routable interface and served authenticated
Redfish reads through a distinct Devlab backend. Device-local and published
reads returned the same shelf identity and healthy status. This component
proof does not qualify fault handling, the RMS integration, host discovery,
DPU services or the full independent workflow runner.

[NICo ARM64 profile](https://github.com/dsx-ai-factory/infra-controller/tree/d7f1b5b675cbad7c7630389ea555d3e214b1ee1e/pxe/mkosi.profiles/scout-oss-aarch64) ·
[NICo hardware discovery](https://github.com/dsx-ai-factory/infra-controller/blob/d7f1b5b675cbad7c7630389ea555d3e214b1ee1e/crates/host-support/src/hardware_enumeration.rs) ·
[Current runner recipe](https://github.com/NVIDIA/dante/blob/1854a4b4edd164b9d33910a5411fa5ddab4818eb/orchestration/blueprints/dsx/devlab/container/Dockerfile) ·
[DPF reference origin](https://github.com/NVIDIA/dante/blob/1854a4b4edd164b9d33910a5411fa5ddab4818eb/orchestration/blueprints/dsx/lib/nico_dpf/README.md)
