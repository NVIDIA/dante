<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# dsx-site simulator sources

This directory holds the dsx-site simulator files that `dsx-site.sh` runs on
the target host. DANTE stages them as `site/` next to DANTE's own in-tree
inputs (`dante/nico-local`, `dante/nico-dpf/{base,dpu}` and the prebuilt
`dante/dpu-shim`).

## Notes

- The simulator uses DANTE's in-tree `nico_vm/assets/nico-local`,
  `nico_dpf/assets/base` and `nico_dpf/assets/dpu` and DANTE's prebuilt DPU
  shim (`src/devtech-dpu-shim`). `stage-dpu-shim.sh` stages the shim.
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
| VM layer | `vmctl` | `6dccd44cbb4c4d1ce63b66df1d0e548c9e6af65a` | `build-vm-source.sh`; reference archive SHA-256 `a0675e7d3976d8241721eac2c9b9693b845c76c25daaccad296a0780c1e8e119` |
| Device models (`mlx5`, `power_reset_controller`) | `vmctl-library` | `4efbc6a2f2174563f9c707d2ad5a09be0ad4ad4f` | `build-vm-source.sh` |
| bmc-mock | `NVIDIA/infra-controller` | `921fe91f7826bb0947e47c9fda74578c26639e32` | `build-dante-bmc-image.sh`; archive SHA-256 `25923e8c8763c384fd94f60c0361dab1beb33dbe424eb097b877fc631cc759fb` |
| StratumSim | StratumSim (`stratum_repository`) | `610b810fc7e0134310a8a0a55e645f94b913b2ff` | `rack-sim/` and `ds9/` image, built by `dsx-site.sh` `build_stratumsim` |
| Base cloud image | Ubuntu 22.04 | `release-20261020` | `build-vmctl-images.sh` (`cloud_image_url`, `cloud_image_sha256`) |
| Host container base image | `docker.io/library/ubuntu:22.04` | `sha256:076e7bf82319619f28dd0aa9c02ab34b055ad37100395b4f49a2ffba04fb5e11` | `host-container/Containerfile` (`host_container.base_image`) |

## Carried patches

| Patch | Applies to | Applied by |
| --- | --- | --- |
| `dante-hardware-only.patch` (`-p7`), `dsx-site-hardware.patch`, `dante-bmc-runtime-secret.patch` (`-p1`) | DANTE `src/dante/pkg/dsx/nico_vm/assets/nico-local` | `dsx-site.sh` `stage_source` |
| `bmc-container-debian-mirror.patch`, `bmc-podman-cache-compat.patch`, `bmc-runtime-password.patch`, `manager-reset-to-defaults.patch`, `bmc-ilo-event-log.patch` | `infra-controller` `921fe91f` `crates/bmc-mock`, after DANTE's `nico-local/bmc-mock/vmctl-bmc-runtime.patch` | `build-dante-bmc-image.sh` |

The DPUs set `netboot: {protocols: [http]}` in `stack-arm64.yaml` (vmctl #309), so
the DPU firmware network-boots over UEFI HTTP only. The hosts set `tpm: {}` (vmctl #310): each
host has a persistent swtpm TPM 2.0, signed by the CA in `<state>/tpm-ca`. The BMC container build keeps
`bmc-podman-cache-compat.patch` because the host container has Podman 3.4, and
bmc-mock's BuildKit cache mounts need Podman 4 or later.

## Sources that need credentials

Every artifact has a build recipe. The StratumSim recipe reads NVIDIA-internal
sources, which are the defaults of its settings. It reads `stratum_repository`
and the private Cargo Git dependencies of StratumSim. Set `stratum_git_token`
if the repositories need credentials.

If the configured registry has the StratumSim image, a run does not need the
credentials.
