<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# NICo source stack on one ARM64 host

This opt-in `--source-stack` profile builds and deploys MicroK8s, a container
registry, NICo, RMS, StratumSIM, vmctl and modeled DPF. It contains no DSX
Exchange, Launch Layer or VMaaS tasks. It requires the current DANTE binary;
older binaries do not understand the new opt-in preparation/build options.

The VM adapter scripts require Python 3.11 or newer on the target (Ubuntu
24.04 supplies Python 3.12). All application and VM builds execute on the SSH target. The controller can
remain on a Mac. The target needs the normal operator-owned Git, Make, SSH,
Docker/Buildx, Snap and Helmfile prerequisites, plus the pinned Stratum Bazel
version and mold. Git access to all pinned sources and private build dependencies
must work on that target. Credentials remain outside the YAML. This generator
does not transfer dirty local source trees or private credentials.

## Deployment sequence

The deploy workflow invokes `deploy-nico` once. Its optional internal stages
run in dependency order; each records its own result and a failure stops the
remaining deployment stages.

| Order | Stage | Operation |
| --- | --- | --- |
| 1 | Existing source, image, cluster, configuration and host preparation | Build NICo/simulator images, prepare MicroK8s and install VM prerequisites |
| 2 | `build-nico-vm-images` | Prepare missing BMC/CNI/PXE inputs and build native VM disks on the SSH target |
| 3 | `build-nico-vm-runtime` | Build helpers and installer media on the same target |
| 4 | `prepare-nico-dpf`, `deploy-nico-prerequisites` | Bind prepared artifacts and install cluster/DPF prerequisites |
| 5 | `deploy-rms`, `deploy-stratum-sim` | Deploy the images built earlier in this invocation |
| 6 | Existing NICo releases, modeled VMs and machine flow | Complete NICo/DPF deployment and onboarding |
| 7 | Existing diagnostics and analysis | Report the completed deployment or its failure |

The four optional build/service stages use `enabled: true` under `deploy-nico`
in this profile. They default to disabled in other workflows. No successful
early return or second deployment invocation is required.

The NICo source must support the DPF path in `helm-prereqs/setup.sh` and its
`NICO_DPF_DPU_INTERFACE` / `NICO_DPF_DPU_CLUSTER_VIP` settings. This path owns DPF
installation; the profile does not additionally call `deploy-dpf` or require
handwritten operator manifests. DPF dependencies include Kamaji; that does not
enable VMaaS. The stock `--dpf` and `--full-stack` profiles are unchanged. This profile uses
DPF service chart version `1.0.0`, matching the existing standalone VM builder
and its deployment-binding checks.

The profile places MetalLB service pools in the modeled routed service network:
`192.168.51.200-192.168.51.220` internally and
`192.168.51.221-192.168.51.230` externally. The PXE attachment requests
`192.168.51.201`; using the generic lab's `192.168.176.*` pools leaves that
LoadBalancer pending and prevents guest DNS configuration.

The bundled vmctl accepts short registry hostnames with explicit ports, such as
`spark-devtech2:5000`, for the generated digest-pinned device packages. After
upgrading the runner to pick up a vmctl fix, rerun `install-nico-vm-prereqs` to
install that bundled binary before resuming VM deployment.

The modeled PXE adapter accepts both chart-provided boot artifacts and the
source-only layout where vmctl supplies the shared artifact volume. It checks
that the artifact producer and HTTP servers use the same volume and verifies
the selected BFB and bootloader URLs before starting machine discovery.
At this point the modeled ToR is not running, so readiness requests for the
configured PXE origin preserve the HTTP Host and path while connecting through
the Kubernetes Service. Guest routing and boot behavior are verified after VM
startup. Explicit boot URLs outside the configured PXE origin are checked directly.

The DANTE ToR layout retains 30 DPU-facing ports, one fabric port and the
admin attachment. This uses 32 of vmctl's 33 slots, leaving one spare. The
two unused ports are removed while preparing the copied topology and fabric
configuration; no vmctl changes or profile-specific admin opt-out are needed.

The single deployment invocation retains the canonical DPF diagnostics and
analysis; the generic
`validate-nico` stage remains disabled as in the DPF template. Local tests and
dry runs do not establish live stack health.

The default three modeled hosts receive 8192 MiB each; DPU sizes are unchanged.
The machine-flow discovery and per-host readiness budget is 1800 seconds. A
first deployment includes Scout downloads, cleanup, validation and reboot
acknowledgments; the generic 900-second budget can expire during that progress.
This changes the observation deadline, not NICo's power-cycle delays or checks.
Set `--source-stack-host-memory-mib` for a different capacity plan. StratumSIM
runs alongside the modeled VM site; this profile does not register a second NICo
simulator site or import its inventory automatically.

StratumSIM uses the existing `pod-ports` endpoint mode so large datasets do not
consume one Kubernetes Service address per device. Device addresses use the
simulator Pod IP and native ports; rerun the StratumSIM task to refresh them
after Pod replacement. The task's default `services` mode remains unchanged.

## Generator options

| Option | Default | Meaning |
|---|---|---|
| `--source-stack` | off | Select this combined ARM64 profile; existing profiles retain their behavior. |
| `--source-stack-stratum-revision` | required | Full Stratum commit SHA. |
| `--source-stack-rms-revision` | required | Full RMS commit SHA. |
| `--source-stack-dataset` | required | Existing local equipment YAML/JSON copied to `equipment.yaml`. |
| `--source-stack-stratum-repository` | NVIDIA internal Stratum Git repository | Source cloned on the build target using its Git credentials. |
| `--source-stack-rms-repository` | `https://github.com/dsx-ai-factory/nv-rms.git` | RMS source cloned on the build target. |
| `--source-stack-bazel-path` | `bazel` | Target-local executable matching the pinned Stratum source. |
| `--source-stack-host-memory-mib` | `8192` | Memory per modeled host; minimum 4096 MiB. |

Standard target, SSH, workspace, port, source-revision and disk-floor options
remain available. This profile builds application images into the local registry
and uses source charts; shared image/chart repository options do not select
prebuilt application images here.

## Generation

Run from the DANTE checkout, replacing the source commits and dataset path with
real inputs. Install PyYAML in the Python environment used for this opt-in
profile. All three source revisions must be pinned; the example variables are
inputs, not literal placeholder commits.

```bash
python3 src/skills/dsx/generate-nico-microk8s-workspace/scripts/generate_workspace.py \
  --source-stack \
  --output /absolute/path/nico-source-stack \
  --workspace-name nico-source-stack \
  --target-host spark-devtech2 --remote-user devtech2 \
  --ssh-key-path "$HOME/.ssh/id_rsa" \
  --repository https://github.com/ahunnargikar-nvidia/infra-controller.git \
  --revision "$NICO_COMMIT" --git-sha "$NICO_COMMIT" \
  --source-stack-stratum-revision "$STRATUM_COMMIT" \
  --source-stack-rms-revision "$RMS_COMMIT" \
  --source-stack-dataset /absolute/path/equipment.yaml
```

The output uses the canonical deploy, destroy and combined YAML filenames.
Use deploy-only to keep the stack running; the combined workflow tears it down.
Cleanup retains the DPF profile's cluster, registry, images, source and runtime
policy and removes RMS/StratumSIM after NICo. Review the generated YAML before
execution. Resume selects `deploy-nico`; it starts from its first enabled stage.
Retained stage results remain available when an operator explicitly disables
already completed stages. This is not automatic stage-level checkpointing.

An interrupted DPF attachment records the Kubernetes fields it changed. If a
later Helm rollout changes those resources, attachment resume will refuse the
drift. Use the existing destroy workflow for a warm teardown and then redeploy;
retain the built artifacts and do not edit ownership snapshots to bypass the
check. DPF controllers must be removed before the modeled networks are withdrawn.

DANTE may also run on Spark itself using the same SSH-based build settings.
Use the [Spark-local runner guide](NICO_SPARK_LOCAL.md) and a Spark-local private
key authorized for that account; do not copy the Mac private key.

The generated README includes host bootstrap, Docker launch and resume commands.

## Private dependency mirrors

If the build target cannot reach an internal Git server, stage authorized bare
Git mirrors on that target and configure the simulator stage's
`stratum_repository` and `rms_repository` to their `file:///absolute/path` URLs.
Keep the full revision pins unchanged. Source preparation does not build images.
Preserve the Git shallow boundary when transferring a shallow checkout; a bundle
alone can omit that metadata. Run `git fsck --no-dangling` on each target mirror
before using it.

For private dependencies, supply a Git config containing exact `url.<mirror>.insteadOf`
mappings through `deploy-nico.build-nico-simulator-images.git_config_path`. DANTE
scopes that config to the build and forwards it to Bazel repository rules. It
does not modify the target user's global Git config. Every mirror must contain
the commits locked by the pinned source.
