<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# dsx-site simulator sources

This directory holds the dsx-site simulator files that `dsx-site.sh` runs on
the target host. DANTE stages them as `site/` next to DANTE's own in-tree
`dante/nico-local` tree.

## Notes

- The simulator uses DANTE's in-tree `nico_vm/assets/nico-local` unpatched:
  `bmc/run-bmc.sh`, its first boot and unit, and the `vm-bmc-mock` adapter
  (`bmc-mock/`). The BMCs run in `run-bmc.sh`'s standalone mode, which
  `stack-arm64.yaml` selects with `BMC_REDFISH_AUTH` and
  `BMC_TLS_CERTIFICATE=self-signed`. Every BMC starts on its factory
  credentials; `configure-dsx-bmc-auth.sh` gives the CSC BMCs the site
  credential and NICo's ingest rotates the others.
- The host BMCs set `VM_BMC_GRACEFUL_RESTART_FORCE_AFTER: 4m` (vmctl #336),
  which `run-bmc.sh` passes to the BMC container. A host at its UEFI shell
  ignores the ACPI shutdown of a Redfish `GracefulRestart`, for example
  after its DPU came back too late for its network boot. The BMC's vmctl shim
  then forces the restart after 4 minutes. The value stays below the vm
  daemon's 5-minute graceful shutdown timeout, so the shim forces the restart
  while the graceful one still runs. The DPU BMCs do not set it.
- The host BMCs of the three data hall units (`dh`, `dh2`, `dh3`) also set
  `BMC_HPE_ILO5_LEGACY_GRACEFUL_RESTART: "true"`, which `run-bmc.sh` passes to
  the `vm-bmc-mock` adapter as `--hpe-ilo5-legacy-graceful-restart`. The
  adapter then runs a Redfish `GracefulRestart` as `ForceRestart` and logs
  `running GracefulRestart as ForceRestart`. NICo sends `GracefulRestart` to
  an HPE BMC when it wants a hard restart. Served gracefully, a request that
  arrives while the host is in firmware, in a network boot or in the disk
  image writer stays pending, and the forced restart above then hits whatever
  the host runs up to 4 minutes later, for example the disk image writer. On
  these three BMCs the 4-minute limit therefore no longer applies to a
  Redfish `GracefulRestart`; the setting stays for a stack that removes the
  HPE one. `GracefulShutdown` and every other reset type are unchanged. A
  `GracefulRestart` of a data hall host never shuts its OS down cleanly: these
  hosts are tenant nodes that NICo images, with no data volume in the stack.
  `dhs-host-bmc` and `csc-host-bmc` do not set it. `run-bmc.sh` accepts the
  setting only for an `hpe_*` profile: `dhs-host-bmc` has one, and
  `csc-host-bmc` uses `supermicro_x13`, where the setting is refused.
  `dhs-host` is ingested by NICo like the data hall hosts, but it runs the
  data hall's services on a data volume, where a restart without a clean
  shutdown costs more, and the setting has not run there. `csc-host` is not
  ingested by NICo: its BMC keeps the site credential.
- The host BMCs of the four units the DPU BMC proxy follows (`dhs`, `dh`,
  `dh2`, `dh3`) set `BMC_TRAY_POWER_SETTLE_SECONDS: 30`, which `run-bmc.sh`
  passes to the `vm-bmc-mock` adapter. A unit on stock DPU BMC firmware
  (`stock_dpu_bmc.units`) is not behind the proxy, so nothing cuts its DPU
  while its host is off: `stock-dpu-bmc-roles.py` removes the setting from
  that unit's host BMC, which then rejects the cycle. NICo's full power cycle of an HPE host
  forces the host off and then sends iLO's `AuxCycle`. A host BMC reaches only
  its host, so it can neither stop the DPU nor see its power state. The
  proxy's power follower stops the DPU when it sees the host stopped. The BMC
  therefore keeps the host off for 30 seconds, then powers it on again, as a
  server set to power on when AC power returns does, and answers the cycle.
  The power-on is the BMC's ordinary one: the unit's board power device
  starts the DPU with its host, and the BMC's event log records "Server
  power restored.", which is what NICo looks for before it goes on; left
  off, the host would get NICo's forced restart, which a powered-off host
  refuses. The 30 seconds are an assumption about the follower, not a
  check: it needs the follower to have seen the host running before, and to
  list the machines within that time. The pinned bmc-mock source below has
  the HPE actions and the tray power cycle hook.
- With `stock_dpu_bmc.board_power` a stock unit gets vmctl-library's board
  power controller instead of that assumption. `stock-dpu-bmc-roles.py` adds
  one device for the unit and binds its `management` port to the host BMC and
  its `compute`, `dpu` and `dpu_bmc` ports to the host, the DPU and the DPU's
  BMC. DANTE's `run-bmc.sh` finds the device in the host BMC and the
  `vm-bmc-mock` adapter cycles the board with it. The device comes from the
  vmctl-library commit the site builds from (vmctl-library #91 or later). The
  BMC shim's two commands for it are vmctl's own (vmctl #383 or later); the
  site builds vmctl's copy of the shim and changes nothing in it. The setting
  also needs a vmctl that scopes a device's power requests to the caller and
  target (vmctl #382). The pin pair for stock units below has all of these.
  A site that sets `vmctl_revision` or `vmctl_library_revision` needs commits
  that have them; `dsx-site.sh` checks the VM source and stops otherwise. The
  unit keeps the power controller its host and DPU share.
- A BMC factory reset also restarts the BMC's network, as a real BMC's restart
  does. bmc-mock's VM backend restores only the BMC's own state, so the BMC
  guest image carries vmctl-library's factory reset network service
  (DANTE's `nico-local/bmc/reset-network.sh` and
  `vm-bmc-reset-network.service`, copied unchanged; the table below pins their
  commit and digests) and a drop-in (`vm-nico-bmc-reset-network.conf`) that
  makes `vm-nico-bmc.service` bring it up and record the reset count before
  the simulator starts. The service does nothing unless a BMC's
  environment sets `BMC_FACTORY_RESET_NETWORK=true`, which the host BMCs of
  `dhs`, `dh`, `dh2` and `dh3` do: their addresses are leased from NICo, and
  NICo's decommission factory resets a host BMC, withholds DHCP from it and
  waits for it to ask again. After a factory reset the service takes each
  interface that holds a DHCP lease down, drops the leased address, brings it
  up and starts a new DHCP client, and records the reset in
  `/var/lib/vm-bmc-reset-network/events.log` in the guest. On the bootstrap
  static addresses it changes nothing. The DPU BMCs and the CSC's BMCs do not
  set it. vmctl-library's `library/bmc/README.md` describes the service.
- Only `csc-host-bmc` sets `BMC_CHASSIS_SERIAL` (`DSX-CSC-0001`, csc-host's
  SMBIOS serial), which `run-bmc.sh` passes to the adapter as
  `--chassis-serial`; the adapter accepts it only for a host BMC with the
  `hpe_proliant_dl380a_gen11` or `supermicro_x13` profile. csc-host-bmc
  uses `supermicro_x13`, the vendor of the CSC hosts the
  `cscHostAutoImage` component reimages; the data hall host BMCs stay HPE. The other
  BMCs keep bmc-mock's MAC-derived serials
  (`0200000N0004` for a host, `MT0200000N0003` for a DPU), which the data hall
  site configurations' expected machines name.
- The site starts its own role stacks (`start-dsx-site-stacks.sh`); DANTE no
  longer has a hardware-only mode. `node-first-boot.sh` is the node image's
  first-boot hook, from DANTE's last nico-local node image.
- The DPF DPUs start on blank targets (`nico-local/blank-dpu`). Each DPU BMC
  has vmctl-library's BlueField-3 RShim device, and `dpu-bmc-proxy` installs
  the stock BFB through it when DPF asks for one, with DPF's `bf.cfg` and the
  virtual-board suffix `dpf-bfcfg/make-bfcfg-suffix.py` writes. It serves the
  BFB at `/bfb/SHA256/NAME` on both OOB gateways' media port; a site config's
  NICo `[dpf.deployments.bf3] bfb_url` names that URL.
- A unit on stock DPU BMC firmware has no proxy in front of it. For a BFB that
  reaches its RShim device without a `bf.cfg` (NICo's native install), the
  device holds the same suffix as its `default_config` parameter, set by
  `stock-dpu-bmc-roles.py default-bfcfg` when the vmctl-library's RShim device
  takes that parameter. `write-dsx-dpu-bfcfg-suffix.sh` writes the suffix for
  both uses.
- `dpu-bmc-proxy` accepts a `DPU_OS` `SimpleUpdate` in two shapes and refuses
  anything else, naming both:

  | Shape | `TransferProtocol` | `ImageURI` | BFB check | `bf.cfg` |
  | --- | --- | --- | --- | --- |
  | DPF | `HTTPS` | `<private IPv4>[:port]/bfb/??<bfb>,bfcfg/<name>?/bfb-to-install` | Fetched from DPF's registry, verified with DPF's CA in the BMC truststore; SHA-256 is the pinned stock BFB's | DPF's, then the virtual-board suffix |
  | NICo native | `HTTP` | `<DNS name or IPv4>[:port]//public/blobs/internal/aarch64/preingestion.bfb` | Fetched over plain HTTP; a well-formed BlueField-3 BFB of any build, its SHA-256 recorded | The virtual-board suffix alone |

  The native shape is the request NICo sends to return a DPU to its vanilla
  OS when it decommissions a managed host. The proxy resolves the server's
  name with the DNS of the BMC's own OOB gateway (the area's relay DNS,
  `handoff-dsx-dhcp.sh`), fetches only that path, from an address in the
  site's networks, without following redirects and up to 4 GiB
  (`nativeInstall.maxBytes`).

  Which vanilla BFB a NICo release publishes as `preingestion.bfb` is NICo's
  choice and changes between releases, so the proxy does not require the
  pinned stock BFB's digest. It requires a well-formed BlueField-3 BFB:

  | Check | Refused when |
  | --- | --- |
  | Framing | The stream is empty or is not a sequence of BFB image records: 24-byte header with magic `0x13026642`, format 1.0 to 1.2, three header words |
  | Completeness | A header or payload is cut short, bytes follow the last record, or a record's bitmap names a following image that is missing |
  | Integrity | A payload's CRC-32 differs from its header's |
  | Bounds | More than 1024 image records, or more bytes than the limit |
  | Platform | The BFB carries no software inventory with `BF3_UEFI` and `BF3_BSP` |

  These checks catch a truncated or corrupted download and a file that is
  not a BFB. They are not a signature check and do not show the image boots.
  A refused BFB fails the task with the reason and installs nothing.

  The DPU's BMC always installs the site's pinned stock BFB, never the
  downloaded bytes: the virtual board and its suffix are qualified with that
  BFB only. The proxy records the BFB NICo named in the BMC's `state.json`
  (`nativeBfb`: URL, SHA-256, size, image count, its software inventory and
  whether it is the pinned BFB), logs it and names it in the task's message.
  When NICo publishes another build, the log carries a notice, the task's
  message names both builds, and the firmware inventory reports the pinned
  BFB's versions, which are the installed ones. NICo's
  managed image (`forge.bfb`) is refused. The native task's messages carry
  the `MessageId` NICo's Redfish client requires, and after a native install
  the BlueField system reports `BootProgress.LastState` `OSRunning`, which
  NICo waits for; DPF's replies are unchanged. The suffix skips its one
  DPF-only install step for a native install, the normalization of DPF's
  cloud-init seed; the DPF pieces it writes (kubelet node IP, HBN AppArmor,
  the nl2doca heal timer) stay inert until DPF provisions the DPU again.
- The lock files have no URLs or registry names. Catalog tags come from build
  inputs. `import-vmctl-images.sh` imports from the artifact catalog.
- Package and source mirrors are `DSX_SITE_*` settings with public defaults.
- The `dpu-bmc-proxy` Go sources are stored as `*.go.txt` and `go.mod.txt`.
  `Archive()` restores their names.
- Every file has an SPDX header or a `.license` sidecar.

The `DSX OS simulator assets` section of `THIRD_PARTY_NOTICE` at the
repository root gives the license notice for these files.

## Pinned sources

| Input | Repository | Revision | Use |
| --- | --- | --- | --- |
| VM layer | `vmctl` | `875e656b22c99690d3af74df815bdec0f24e05fd` (main, #350) | `dsx-site.sh`; reference archive SHA-256 `bf5f7a9924900ae8a217d71349c1f2276777bb03a660e6020310a2ce9a61c3a0` |
| Device models (`mlx5`, `power_reset_controller`, `rshim`) | `vmctl-library` | `37c96f48f6b4e17ce84c27d1e6f798f3f77f9533` | `dsx-site.sh`; built against the vmctl pin above |
| Native QEMU | `vmctl`'s own recipe | QEMU 11.1.0, build ID `c076efd3c4e9d068778638c8e51966411ce8c24b9084f341c23e15f23891f390` (arm64) | `native-devices-arm64.lock.json`; `dsx-site.sh` `build_native_qemu` |
| VM layer, with a stock DPU BMC unit only (temporary) | `vmctl` | `79ecec35cc8a09ec422a40029214ae937e533d75` (main, #386) | `dsx-site.sh` `STOCK_DPU_BMC_VMCTL_PIN`, used when `stock_dpu_bmc.units` names a unit and no revision is set; reference archive SHA-256 `c39d9046891aaf7cb3f19604ff62dbc02c1a707ab24e82b36bd2589f10b82644`. Retire with the next pin move |
| Device models, with a stock DPU BMC unit only (temporary) | `vmctl-library` | `b81401441b9a9144eaf75387e4894d5db29d0bf3` (main, #91) | `dsx-site.sh` `STOCK_DPU_BMC_VMCTL_LIBRARY_PIN`; adds `bluefield-fru`, the RShim device's `default_config`, `bluefield-mctp` and `board_power_controller`; its `mlx5` device needs vmctl #373 or later |
| Native QEMU, with a stock DPU BMC unit only (temporary) | `vmctl`'s own recipe | QEMU 11.1.0, build ID `8814a43ab90b92a42a96f1ac1f030c058195863b8a04364be3ff0fb0c7c412f1` (arm64) | `native-devices-arm64-stock-dpu-bmc.lock.json`; the archive digest is the one of the first site build of this build ID, which the catalog serves to later sites. The mlx5 option ROM is not byte-reproducible between builds: its reference digest is from an earlier build of the same sources, and a differing one is logged |
| bmc-mock | `dsx-ai-factory/infra-controller` | `a2cad48adaea511f408e35746216bd52164038f8` (main, #10317; DANTE's `nico-local/bmc-mock/source.env`) | `build-dante-bmc-image.sh`; archive SHA-256 `254fa83f9ee8f82a7b7b2f3be24b8175e2d59a26c6d580f797d7fd5eb254b800` |
| BMC factory reset network service | `vmctl-library` | `ba47d51f7aeb25954fa5f1e8059082e8d937b511` (main, #85), `library/bmc/reset-network.sh` and `library/bmc/vm-bmc-reset-network.service` | DANTE's `nico-local/bmc/`, installed by `build-bmc-image-guest.sh`; SHA-256 `22e088255ea25d3ee8961257fb1d11445ff3a0b78898f5943da515192a8f7295` and `95902ca87fc59338b0dfb4e9f3194a03a5946544203c2801b17e0db69848cf33`. Independent of the two device pins above |
| Stock BFB | NVIDIA BlueField BFBs | `bf-bundle-3.4.0-92_26.04_ubuntu-24.04_64k_prod.bfb`, SHA-256 `691173d8fa6926f79549683ce885347fdf0eee686b3eb54bd176af7b078bf8d1` (DANTE's stock-bfb.json) | `configure-dsx-dpu-bmc-proxy.sh` (`DSX_SITE_STOCK_BFB_URL`) |
| RShim tools | NVIDIA DOCA 3.4.0, Ubuntu 24.04 arm64 | `rshim_2.7.3-0.g17aaf11.2604086_arm64.deb`, SHA-256 `b796cf5ec6b665acfb957f83df5a6a6be5b505bf5c3e67aaa10fa913e8f31cbb` | `build-vmctl-images.sh` BMC image (`DSX_SITE_RSHIM_DEB_URL`) |
| InfraSim | InfraSim (`stratum_repository`) | `6860b1dfcea28878cc983a362fab330982d43138` | `rack-sim/` image, built by `dsx-site.sh` `build_stratumsim`; its builder installs packages from the Ubuntu snapshot `infrasim_builder` (`package-snapshots.json`: the commit's commit time) |
| Base cloud image | Ubuntu 22.04 | `release-20261020` | `build-vmctl-images.sh` (`cloud_image_url`, `cloud_image_sha256`); the BMC and DPU images upgrade to Ubuntu 24.04, and the node image installs its jammy packages, from snapshot `guest_noble`/`guest_jammy` (`package-snapshots.json`) |
| VMaaS worker edk2 | Ubuntu `qemu-efi-aarch64` | `2025.11-3ubuntu7` from snapshot `edk2` (`package-snapshots.json`) | `vmaas-worker-kvm.lock.json`; `dsx-site.sh` `build_vmaas_edk2` |
| arm64 iPXE | Debian `ipxe` | `1.21.1+git20250501.dad20602+dfsg-1` from snapshot `debian_trixie` (`package-snapshots.json`) | `setup-dante-hardware-network.sh` |
| Router image packages | Debian trixie | snapshot `debian_trixie` (`package-snapshots.json`, Debian 13.7) | `build-vmctl-images.sh` (`debian_trixie_snapshot`, `debian_snapshot_url`); `debian-router.packages` pins that snapshot's versions |
| Host container base image | `docker.io/library/ubuntu:24.04` | `sha256:168a88cc61bdd95c8f871e3903d4e0a525e340c2b28a70dadd6d1503ecc7c391` (multi-architecture index, 2026-12-04) | `host-container/Containerfile` (`host_container.base_image`) |
| NVKE node OS image (`csc_host_os: nvke`) | [dsx-ai-factory/nvke](https://github.com/dsx-ai-factory/nvke) `os-image/v0.2.0` (v0.22.0), non-FDE, Ubuntu 24.04.5, Kubernetes v1.36.3, Packer 1.15.4 | `400c24fb6465b042be883d6b62472528520d6291` | `nvke/nvke-node-arm64.lock.json`; built by `dsx-site.sh` `build_nvke_os_image` with the repository's Packer recipe, then `nvke/build-nvke-vmctl-image.sh` adds the vmctl guest contract and the CSC bootstrap tools (nerdctl 2.3.5, kind v0.32.0, kubectl v1.36.0, helm v4.2.4, clusterctl v1.12.3, oras 1.3.0), pinned by SHA-256 in the same lock |

The `vmctl_revision`, `vmctl_library_revision` and `infrasim_commit` settings
replace the vmctl, vmctl-library and InfraSim revisions for a run.

## Carried patches

None. `build-vm-source.sh` combines vmctl and vmctl-library at the selected
commits and changes only the devices' `go.mod` `replace` directives to point
at the combined tree. `stage_source` checks the staged source for a marker of each
vmctl feature that the site uses: `update-device` in the BMC shim (#330),
`vm stack identity` (#334), the BMC GracefulRestart escalation (#336), the
one-shot network boot (#308), UEFI HTTP boot (#309) and the persistent TPM
(#310).

The DPUs set `netboot: {protocols: [http]}` in `stack-arm64.yaml` (vmctl #309), so
the DPU firmware network-boots over UEFI HTTP only. The hosts set `tpm: {}` (vmctl #310): each
host has a persistent swtpm TPM 2.0, signed by the CA in `<state>/tpm-ca`.

## Sources that need credentials

Every artifact has a build recipe. The InfraSim (formerly StratumSim) recipe
reads sources that are not public yet: `stratum_repository`, which has no
default, and the private Cargo Git dependencies of InfraSim. Set
`stratum_repository`, and `stratum_git_token` if the repositories need
credentials.

If the configured registry has the InfraSim image, a run does not need the
credentials.
