<!-- SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

# DSX test hosts on EC2

Reusable, independent Ubuntu 24.04 hosts for DANTE DSX/DPF testing. The default
is one `m8g.metal-24xl` Arm host (96 CPUs, 384 GiB RAM), with a 1024 GiB encrypted
gp3 disk, 6000 IOPS, 250 MiB/s, scoped SSH access, SSM, and required IMDSv2. These
hosts have no GPU. A dedicated VPC, subnets, security group, and Elastic IPs are
created for each deployment. Bare-metal creation has a 40-minute timeout.

Use [the team runbook](../../../../docs/pages/docs/Using%20Dante/ec2-test-environment.md) for
credentials, initialization, reviewed plans, lifecycle commands, and DANTE
workload setup. Run `python3 hosts.py --help` for the command interface.

`hosts.py init` copies these Terraform sources into a new private directory
outside every Git checkout. It checks the selected AWS profile's account and
pins a matching Canonical Ubuntu AMI. Runtime variables, state, and plans stay
in that directory; credentials exist only in process memory and child process
environments. The committed module directory is never a working state directory.

If provider download or validation fails after `init` has created the workspace,
repair that initialization in the same directory:

```sh
terraform -chdir="$EC2_WORKSPACE" init -input=false
terraform -chdir="$EC2_WORKSPACE" validate
```

These commands initialize providers and validate configuration; they do not
apply infrastructure. Then return to `hosts.py plan`. Do not create a second
state directory to recover an existing deployment.

Keep the original workspace to manage and destroy its resources. Source copies
are immutable: a new workspace uses new Terraform state and creates a separate
deployment; it does not adopt resources from an old workspace. Edit only the
original workspace's `terraform.tfvars.json` for supported variable changes,
then make and review a new plan. AMI changes, disk changes, and host removals can
replace or delete resources; normal apply refuses these unless `--allow-delete`
is explicitly supplied. Destruction requires `plan --destroy` followed by
`destroy`. Stopping hosts retains their EBS volumes and Elastic IP charges.

Advanced settings live in the workspace's `terraform.tfvars.json`:

| Variable | Default | Meaning |
| --- | --- | --- |
| `tags` | `{}` | Additional resource tags; deployment ownership tags are managed by the module. |
| `vpc_cidr` | `10.43.0.0/16` | A private IPv4 `/16`; each selected AZ receives a `/24` subnet. Avoid workload network overlap. |
| `enable_ssm` | `true` | Create a dedicated instance role and enable the SSM agent. |
| `extra_ports` / `extra_ports_allowed_cidrs` | Empty lists | Additional TCP ingress with explicit restricted IPv4 sources. SSH tunnels usually suffice. |
| `root_volume_iops` | `6000` | gp3 IOPS for every host; accepted range 3000–16000. |
| `root_volume_throughput` | `250` | gp3 MiB/s for every host; range 125–1000, no greater than IOPS ÷ 4. |
| `instances.<name>.root_volume_size` | `1024` | Per-host root disk GiB; integer at least 500. |
| `instances.<name>.instance_type` / `architecture` | `m8g.metal-24xl` / `arm64` | Must agree with each other and the AMI. |
| `instances.<name>.availability_zone` / `ami_id` | Set by initialization | Explicit placement and pinned image. Removing `ami_id` opts into Terraform's latest matching Canonical Ubuntu image on each plan. |
| `instances.<name>.nested_virtualization_enabled` | `false` | Required for a separately reviewed virtual EC2 host; use only an AWS-supported type. Bare-metal defaults need no nested option. |
| `instances.<name>.cpu_core_count` / `threads_per_core` | Unset | Optional AWS CPU options, applied only when nested virtualization is enabled. |
| `instances.<name>.ssh_public_key_paths` | `[]` | Explicit developer `.pub` files installed only on this host, in addition to the global operator keys. |
| `instances.<name>.ssh_allowed_cidrs` | `[]` | Additional restricted IPv4 SSH sources in a security group attached only to this host; requires per-host public keys. |

Keep `name`, `region`, and `expected_account_id` consistent with the workspace
identity. Public-key paths and SSH CIDRs may be changed explicitly, but changes
to installed keys replace hosts because they change cloud-init user data.
Keep both per-host SSH lists empty until the assigned developer's public key
and permitted source ranges are known. The helper hashes every selected key
when reviewing a plan, including per-host keys, and rejects later changes.

The bootstrap installs Go 1.26.10, Node.js 22.23.3/npm, C/build tools, binutils, just 1.39.0, ripgrep,
Docker/Buildx, Helm, Helmfile, VM build dependencies, and a ready MicroK8s
`1.32/stable` cluster with DNS and storage. It checks non-root virtualization,
compilation, DANTE-compatible recipe execution and cluster access before
writing its completion marker. DANTE
installs the exact VM runtime, QEMU, Packer, firmware and DSX services for the
workload. See the runbook's `--prepare-existing` procedure to bring an idle host
up to date without Terraform apply or changes to its SSH keys. Keep private
workspace source copies unchanged. EC2 running status alone does not establish
successful bootstrap or a passing DPF workflow.

Offline helper regressions:

```sh
python3 -m unittest discover -s iac/one_shots/aws/dsx-test-hosts/tests -v
```
