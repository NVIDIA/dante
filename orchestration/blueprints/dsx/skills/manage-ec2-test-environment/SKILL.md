---
name: manage-ec2-test-environment
description: Provision, inspect, stop, start, or remove EC2 development hosts used for DANTE NICo/DPF tests, and prepare their modeled DPF workload. Use for this repository's dsx-test-hosts environment, not arbitrary AWS infrastructure or EKS deployment.
---

<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# Manage the EC2 test environment

Run from a DANTE checkout containing
`iac/one_shots/aws/dsx-test-hosts/hosts.py`. If this skill was exported, locate
that checkout before proceeding; exporting the skill does not copy the
Terraform module. Read `docs/pages/docs/Using Dante/ec2-test-environment.md`
for the commands, bootstrap procedure, and current workload limits.

## Cloud lifecycle

Use the module's `hosts.py` helper. It isolates local state in an external
workspace, exports AWS CLI credentials only into the Terraform child
environment, validates the account, and scopes stop/start to state-owned
instances with matching deployment tags. Do not replace it with an
account-wide instance search or reuse an unrelated state file.

Resolve the user's existing authorization and choices: operation, account,
AWS profile, region/zones, deployment name, host count, public SSH key, and
permitted SSH CIDR. Preserve choices already established in the conversation.
Read-only preparation and plan review can proceed while a material missing
choice is resolved. Do not create new cloud resources merely because this
skill was invoked. For an already authorized operation, continue without a
second approval ritual; `--yes` bypasses the helper's interactive prompt.

Default to one Arm `m8g.metal-24xl` host for an unspecified count. Three hosts
mean three independent DPF labs, each with 96 CPU cores, 384 GiB RAM, and a
1 TiB encrypted gp3 disk. They provide no GPUs. G6e is an x86 GPU family and
is not an equivalent Arm/KVM target. Verify current AWS support before
selecting a different architecture or virtualization mode.

Before apply, inspect instance availability, quota, the saved plan, and
regional compute/storage/public-IP costs. A normal apply should not delete
or replace existing resources; investigate such a plan before considering
`--allow-delete`. A config change invalidates a saved plan. Stop after an
account/tag mismatch, unexpected replacement, unavailable capacity, or
bootstrap failure; diagnose the concrete cause instead of repeatedly
applying or broadening access.

Keep private configuration, state and backups, saved plans, and credentials
outside Git. Use only explicitly selected public keys and narrow SSH ranges;
leave extra ingress empty unless the workload requires an authorized port.
Keep private account/host identifiers out of public or shared examples.
Private user handoffs may include the connection details needed to operate
their hosts. Do not expose private keys or generated secrets in summaries.

## Prepare and exercise DPF

Verify cloud-init's completion marker, non-root KVM/vsock access,
passwordless sudo, Docker/Buildx, Helm/Helmfile, Go/C compilation, just,
architecture, free disk, and a ready MicroK8s node with DNS/storage. The EC2
bootstrap installs shared prerequisites and MicroK8s `1.32/stable` with pod
CIDR `10.1.0.0/16` and Calico pinned to the EC2 interface. For older idle hosts,
use the guide's rendered bootstrap with `--prepare-existing`; preserve keys,
state and private Terraform source copies. DANTE installs its exact QEMU,
Packer, firmware and VM runtime; avoid competing installations.

For full DSX deploy, destroy, redeploy or resume requests on an EC2 host, use
[generate-dsx-workspace](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-dsx-workspace/SKILL.md) and the same
host-neutral DSX prompts used for other remote targets. Verify the full
profile's requirements before selecting it.

For the NICo/DPF component tests described here, use the compatibility
[component workspace skill](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/dsx/skills/generate-nico-microk8s-workspace/SKILL.md).
Its source templates and generator live beside this skill in the
repository; read its `SKILL.md` when applying it. Generate with `--dpf
--dpf-host-arch arm64 --machines 3` and compatible immutable NICo and DANTE
revisions. Preserve the baseline three YAMLs and prepare an execution copy.

The guide records the non-obvious EC2 adjustments:

- Generate registry settings with the host's private address, then set only
  `ssh.ip_address` to the public management endpoint when running remotely.
- Set `install-nico-vm-prereqs.vm_source_revision` to the full commit SHA
  in the DSX blueprint's `assets/ci/vmctl-artifacts/fetch-release.sh`.
- Clear both explicit MFT package paths to select the built-in pinned downloads.
- Run the source/registry/MicroK8s workload bootstrap before the DPF profile,
  reusing the host cluster with `install_if_missing: false`. Match its pod CIDR, and avoid
  overlap with the modeled admin, OOB, and fabric subnets.
- Keep top-level lifecycle selectors and nested DPF flags enabled. An
  empty-fleet NICo readiness test does not exercise the 13-VM DPF lifecycle.

Dry-run a validation copy using the repository's runtime settings before
standard execution. Preserve the Visualizer and run-scoped reports. Observe
real task exits and the DPF provisioning gates: three Expected Machines,
13 guests, DPUCluster/BFB readiness, devices/nodes/services, and machine
readiness. The generic `validate-nico` suite is skipped in this profile.
Do not describe host setup, an image build, or the experimental full-stack
template as a completed DPF E2E test.

When RMS is in scope, use the canonical `deploy-rms` task after cluster
bootstrap, attach NICo through the configured RMS endpoint, and preserve
`NICO_SKIP_RMS` so prerequisites do not create a second release. Define an
actual Core-to-RMS request as attachment evidence. Read the RMS task docs
before composing its source/chart/image settings and teardown.

## Cleanup and handoff

Use the saved workload to deregister Expected Machines and remove DPF
services, guests, and owned network attachments before stopping or destroying
EC2. For separate RMS, follow NICo applications → guarded RMS removal → NICo
infrastructure. Verify cleanup while the cluster is reachable. Preserve
ownership records and diagnose failure before attempting later destructive
steps. The DPF profile retains cluster, registry, source, and image caches.

Use `hosts.py stop/start` for retained hosts and `plan --destroy` followed by
`destroy` for removal. Preserve local state through verified destruction and
save authorized reports before deleting disks. Report resource lifecycle and
workload validation separately, including exact failures or untested gates,
remaining billable resources, and the private workspace needed for cleanup.
