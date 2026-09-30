<!--
SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
SPDX-License-Identifier: Apache-2.0
-->

# EC2 development test environment

This environment provisions independent Ubuntu hosts for DANTE development and
modeled NICo/DPF tests. **Keep this environment on `dev`; exclude it from
`dev` → `main` promotion.** The footprint is
`iac/one_shots/aws/dsx-test-hosts/`,
`src/skills/dsx/manage-ec2-test-environment/`, this page, and their catalog,
validation-workflow, and agent-guide integration changes.

The default is one `m8g.metal-24xl` Arm host with 96 CPU cores, 384 GiB RAM,
and a 1 TiB encrypted gp3 root disk. `--host-count 3` creates three independent
labs, each able to run its own three-machine, 13-VM DPF topology. It does not
distribute one lab across three EC2 instances. These hosts have no GPUs;
successful modeled tests do not validate GPU workloads or physical BlueField
hardware. See the [AWS M8g specifications](https://aws.amazon.com/ec2/instance-types/m8g/).

G6e uses x86 AMD CPUs and NVIDIA L40S GPUs; it is not an Arm replacement.
G6e is also absent from AWS's supported nested-virtualization families. This
profile uses Arm bare metal for KVM access. Check current
[G6e specifications](https://aws.amazon.com/ec2/instance-types/g6e/) and
[nested-virtualization support](https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/amazon-ec2-nested-virtualization.html)
before choosing a different instance type.

## Provision hosts

Use Python 3, Terraform 1.5 or newer within the module's declared version
range, and AWS CLI v2 with your own authenticated profile. For an SSO profile,
run `aws sso login --profile "$AWS_PROFILE"` first. Select an account, region,
available zones, and a unique deployment name. Check regional instance
availability, Standard On-Demand vCPU quota, and pricing before applying;
three default hosts require 288 vCPUs.

Set the variables below to your own values. `SSH_PUBLIC_KEY` is an explicitly
selected existing public key; its private key stays on your workstation.
`SSH_CIDR` is the narrow source range from which you connect. Keep the private
workspace outside all Git checkouts and preserve it for subsequent cleanup.

```bash
EC2_HELPER="$PWD/iac/one_shots/aws/dsx-test-hosts/hosts.py"
EC2_WORKSPACE="$HOME/dante-environments/my-dsx-lab"

python3 "$EC2_HELPER" init \
  --workspace "$EC2_WORKSPACE" \
  --profile "$AWS_PROFILE" \
  --region "$AWS_REGION" \
  --expected-account-id "$AWS_ACCOUNT_ID" \
  --name my-dsx-lab \
  --ssh-public-key "$SSH_PUBLIC_KEY" \
  --ssh-cidr "$SSH_CIDR" \
  --zone "$AWS_ZONE"

python3 "$EC2_HELPER" plan --workspace "$EC2_WORKSPACE"
python3 "$EC2_HELPER" apply --workspace "$EC2_WORKSPACE"
python3 "$EC2_HELPER" status --workspace "$EC2_WORKSPACE"
```

For three labs, add `--host-count 3` and, optionally, three `--zone` arguments
to `init`. Hosts use the zones in round-robin order. Review the saved plan
and its cost before `apply`; the helper does not calculate a price. At the
default disk settings, account for each instance, 1,024 GiB gp3 storage,
6,000 provisioned IOPS, 250 MiB/s throughput, and a public IPv4 address, plus
data transfer. Use current [EC2](https://aws.amazon.com/ec2/pricing/on-demand/),
[EBS](https://aws.amazon.com/ebs/pricing/), and
[public IPv4](https://aws.amazon.com/vpc/pricing/) prices for your region.
Stopping hosts ends instance compute charges but retains billable disks and
allocated public addresses.

| Setting | Default or required value | Meaning |
| --- | --- | --- |
| `--workspace` | Required absolute path outside Git | Owns copied Terraform sources, configuration, plans, and local state. |
| `--profile`, `--region`, `--expected-account-id` | Required operator choices | AWS CLI credential source, placement, and account guard. |
| `--name` | Required unique name | Deployment identity used by resource tags and lifecycle checks. |
| `--ssh-public-key`, `--ssh-cidr` | Required explicit selections | Public key to install and permitted SSH source range. |
| `--zone` | Required; repeatable | Placement zones, assigned in order. |
| `--host-count` | `1` | Number of independent hosts. Use `3` for three separate labs. |
| `--instance-type`, `--architecture` | `m8g.metal-24xl`, `arm64` | Instance type and matching AMI architecture; `x86_64` is available for a separately reviewed profile. |
| `--ami-id` | Latest matching Canonical Ubuntu 24.04 at initialization | `init` resolves and pins the AMI, or validates your explicit AMI. Later plans retain that pin. |
| Root disk | 1,024 GiB gp3 | Editable per-host settings in the private Terraform variables. |
| Extra ingress ports | None | Keep registry, Kubernetes, and application endpoints private; use SSH tunnels. |
| `--aws-bin`, `--terraform-bin` | Executables on `PATH` | Override CLI locations when needed. |

Initialization makes read-only AWS calls to check the account and resolve the
AMI, then initializes and validates the copied Terraform configuration. The
private workspace contains `workspace.json`, `terraform.tfvars.json`,
`terraform.tfstate` and its backup, and the reviewed plan and metadata.
Copied template hashes are checked on subsequent operations; editing or
replacing those templates is not an upgrade mechanism. Retain the original
workspace to manage its resources; a new workspace creates another deployment.

The helper obtains temporary credentials through AWS CLI and passes them to
Terraform in the child environment. It checks the expected account without
writing credentials or changing AWS configuration. Apply and destroy consume
their saved plans and reject configuration changes since planning. Ordinary
apply rejects deletion or replacement unless `--allow-delete` is explicit.
Mutating commands prompt by default; `--yes` supports an already authorized
operation in automation. It does not grant permission for unrelated resources.

The stack uses isolated local state, on-demand instances, IMDSv2, encrypted
disks, restricted SSH, and optional SSM. Do not copy state, plans, private
variables, keys, or workload credentials into the repository. Back up the
private workspace securely; do not initialize a second state for existing hosts.

## Verify the host

### Give developers access

Developers with AWS account access can use AWS CLI v2 and the Session Manager
plugin after authenticating their own profile. Their IAM policy must permit
`ssm:StartSession` on the assigned instance and the selected session document,
plus the appropriate own-session resume/termination operations. The instance
profile created by this module enables the host agent; it does not grant
developers permission to start sessions. Scope caller permissions to their
assigned hosts through instance ARNs or deployment/host tags.

```bash
aws sso login --profile "$AWS_PROFILE"
aws --profile "$AWS_PROFILE" --region "$AWS_REGION" ssm start-session \
  --target "$ASSIGNED_INSTANCE_ID"
# In the session, use the prepared developer account:
sudo -iu ubuntu
```

An interactive session normally starts as `ssm-user`; account-specific
Session Manager preferences may select a different user. Use the `ubuntu`
account for the documented toolchain, kubeconfig and group membership.
SSM requires no inbound SSH port. Session Manager supports port forwarding
for local dashboard access without exposing application ports.

For developers using SSH, collect each public `.pub` key, approved source
CIDR and assigned host. Keep their private keys on their own computers.
Configure these optional fields in that host's entry in the private
`terraform.tfvars.json`; leave the global operator key and CIDRs intact:

| Per-host setting | Default | Meaning |
| --- | --- | --- |
| `instances.<name>.ssh_public_key_paths` | `[]` | Public-key files to install on only this host, added to global operator keys. |
| `instances.<name>.ssh_allowed_cidrs` | `[]` | Additional restricted IPv4 SSH ranges, attached through a security group unique to this host. Per-host public keys must also be selected. |

For example, merge the following fields into the assigned host entry,
preserving its existing AMI, zone and other settings:

```json
{
  "ssh_public_key_paths": ["/absolute/operator/path/developer.pub"],
  "ssh_allowed_cidrs": ["192.0.2.25/32"]
}
```

The address and key path above are placeholders. A key assigned to `lab-02`
is not installed on `lab-01` or `lab-03`; its additional source range is
attached only to `lab-02`. All selected keys authenticate as `ubuntu` with
the same sudo privileges, so dedicate each host to its assigned developer.
The lists remain empty until real keys and permitted ranges are provided.

Review the plan before any apply: updating keys changes user data and
therefore replaces the host. For live access grants, explicitly install the
authorized public key and scoped ingress separately while preserving existing
keys and workload data, and record the same configuration for replacements.
The prerequisite bootstrap's `--prepare-existing` mode never grants SSH access.
Do not modify the immutable sources of an older private helper workspace to
add fields; preserve its state and use an explicitly reviewed migration for
Terraform feature upgrades.

### Check readiness

Use the public and private addresses from `status`. SSH as `ubuntu` with the
matching private key. Allow bare-metal startup and cloud-init to finish:

```bash
ssh -i "$SSH_PRIVATE_KEY" "ubuntu@$HOST_PUBLIC_IP" \
  'sudo timeout 900 cloud-init status --wait && test -f /var/lib/dsx-host-bootstrap-complete'
ssh -i "$SSH_PRIVATE_KEY" "ubuntu@$HOST_PUBLIC_IP" \
  'uname -m; free -h; df -h /; test -r /dev/kvm && test -w /dev/kvm && test -r /dev/vhost-vsock && test -w /dev/vhost-vsock && sudo -n true && docker info >/dev/null && docker buildx version && command -v strings && go version && just --version && helm version --short && helmfile --version && kubectl --kubeconfig=$HOME/.kube/dsx-host.config get nodes'
```

Bootstrap installs the following shared prerequisites before recording
`/var/lib/dsx-host-bootstrap-complete`:

| Prerequisite | Installation and validation |
| --- | --- |
| Developer tools | Git, Make, just 1.39.0, ripgrep, binutils, Python/PyYAML/venv and build-essential. Go 1.26.7 matches `src/vm/go.mod`; the release checksum is verified. Node.js 22.23.3/npm supports the UI build and uses pinned release checksums. Both Go and C programs are compiled and run as `ubuntu`; a representative DANTE Justfile is parsed and executed. |
| VM build dependencies | Meson, Ninja, pkg-config, QEMU development libraries, Arm cross-compiler, xorriso, skopeo, networking and archive tools. |
| Containers and charts | Docker, Buildx, Compose, Helm 3.21.4 and Helmfile 1.7.4; release archives are checksum-verified and Docker is checked as `ubuntu`. |
| Virtualization | Non-root read/write access to KVM and vhost-vsock, persistent vsock module and device permissions, passwordless sudo, and at least 300 GiB free build storage. |
| Kubernetes | Single-node MicroK8s `1.32/stable`, matching DANTE's default, with ready Calico, DNS and hostpath storage. The pod pool must be `10.1.0.0/16`; Calico autodetection is pinned to the EC2 default-route interface so modeled guest bridges do not change its node address. |
| Kubernetes access | `ubuntu` joins the `microk8s` group; a mode-0600 kubeconfig is saved to `~/.kube/dsx-host.config`, and also to `~/.kube/config` only if absent. `kubectl` and Helm access are verified as `ubuntu`. |

DANTE installs the exact QEMU, Packer, firmware, binfmt and VM daemon versions
required by each workload. Its package ownership tracking retains packages
that already existed, including these shared developer tools. MicroK8s is a
shared prerequisite; keep the DPF profile's cluster-retention settings.
The checksum-verified just release matches `install_just.sh`; Ubuntu 24.04's
older package cannot parse DANTE's grouped recipes. The bootstrap exercises
recipe groups, working directories, optional imports and `env()` as `ubuntu`.
Diagnose cloud-init failures before deployment. Do not delete APT lock files
to bypass an active package operation.

### Prepare an existing idle host

New deployments use the current bootstrap automatically. For hosts created
from an older template, run this same bootstrap in `--prepare-existing` mode
over SSH or SSM. This mode preserves SSH keys, SSM and instance metadata,
waits for cloud-init with a 15-minute bound, and takes an exclusive lock.
Completed cloud-init errors are reported and allowed through for repair;
timeouts, running status and unrecognized status stop preparation before any
host changes. The original cloud-init error record remains available even
after repair, so check the new bootstrap completion marker and readiness
commands to verify the repaired host.
It removes the old completion marker first and recreates it only after all
checks pass. APT installs required packages without a general OS upgrade.

Render from the repository root with Terraform; this expression needs no
provider, credentials, state or infrastructure apply:

```bash
BOOTSTRAP_SCRIPT=$(mktemp)
printf '%s\n' 'base64encode(templatefile("iac/one_shots/aws/dsx-test-hosts/user_data.sh.tftpl", {public_keys=[], enable_ssm=false}))' \
  | terraform console \
  | python3 -c 'import base64,json,sys; sys.stdout.buffer.write(base64.b64decode(json.load(sys.stdin)))' \
  >"$BOOTSTRAP_SCRIPT"
bash -n "$BOOTSTRAP_SCRIPT"
scp -i "$SSH_PRIVATE_KEY" "$BOOTSTRAP_SCRIPT" "ubuntu@$HOST_PUBLIC_IP:/tmp/dsx-host-bootstrap.sh"
ssh -i "$SSH_PRIVATE_KEY" "ubuntu@$HOST_PUBLIC_IP" \
  'sudo bash /tmp/dsx-host-bootstrap.sh --prepare-existing'
rm -f "$BOOTSTRAP_SCRIPT"
```

Use the same remote `bash ... --prepare-existing` command when transferring
the rendered script through SSM. The flag is required for this rendering:
the first-boot mode installs the selected public keys, and this example has
none. Open a new login after bootstrap to refresh group membership.

Bootstrap can be rerun after a failure. It only configures clusters with its
`/var/lib/dsx-microk8s-bootstrap-owned` marker; preexisting unowned clusters
are verified without refresh or reset. A different pod CIDR, missing addons
or different Calico autodetection needs investigation before readiness can
pass. No NICo source credentials, developer private keys, images, or workload
configuration are copied to other hosts. Developers bring their reviewed
source revision and access credentials when preparing their own workload.

Retain existing private Terraform workspaces unchanged. Their copied sources
are immutable; this host preparation does not modify state or replace hosts.
A fresh deployment uses the updated module. An older deployment that recreates
hosts from its original sources needs this preparation step again.

## Prepare one DPF workload

Use a reviewed DANTE checkout and a compatible immutable NICo source revision.
Run the generator from that checkout. The NICo source must be accessible from
the EC2 host using the operator's normal access method; the Terraform stack
does not distribute source credentials.

```bash
DPF_WORKSPACE="$HOME/dante-workspaces/my-dpf-lab"
python3 src/skills/dsx/generate-nico-microk8s-workspace/scripts/generate_workspace.py \
  --dante-repo "$PWD" \
  --output "$DPF_WORKSPACE/generated" \
  --workspace-name my-dpf-lab \
  --target-host "$HOST_PRIVATE_IP" \
  --remote-user ubuntu \
  --ssh-key-path "$SSH_PRIVATE_KEY" \
  --repository "$NICO_REPOSITORY" \
  --revision "$NICO_COMMIT_SHA" \
  --visualizer-port 8888 \
  --dpf --dpf-host-arch arm64 --machines 3
```

Keep the three generated YAMLs as the baseline. Create an execution copy,
including its hidden `.env` file, once:

```bash
mkdir -p "$DPF_WORKSPACE/run"
cp -a "$DPF_WORKSPACE/generated/." "$DPF_WORKSPACE/run/"
```

Set `SSH_USER=ubuntu` and leave `SSH_PASSWORD` empty for key authentication;
keep `.env` mode `0600`. Apply these changes consistently to the execution
copies:

| Configuration path | Execution value |
| --- | --- |
| `ssh.ip_address` | The host's public SSH address when running from your workstation. |
| Registry addresses throughout the file | Keep the host's **private** address generated above, reachable from the host and modeled guests. |
| `deploy-nico.install-nico-vm-prereqs.remote_vm_source_path` | Absolute host path to `src/vm` from the same reviewed DANTE revision. Stage that source on the host first; DANTE builds the native runtime. Do not also set a binary override. |
| `deploy-nico.prepare-nico-dpf.dpf.mft_arm64_package_path` | Empty string to use the built-in pinned package download. |
| `deploy-nico.prepare-nico-dpf.dpf.mft_host_package_path` | Empty string to use automatic host-architecture package selection. |
| `tofu.iac_directory` | Absolute DANTE `iac` path visible to the DANTE process; `/dante/iac` in the local-run container. |

After staging the reviewed VM source, set `REMOTE_VM_SOURCE_PATH` to its
absolute host path and run this edit once. It requires PyYAML on the
workstation and preserves the baseline files:

```bash
export DPF_WORKSPACE HOST_PUBLIC_IP REMOTE_VM_SOURCE_PATH
python3 - <<'PY'
import os
from pathlib import Path
import yaml

run = Path(os.environ["DPF_WORKSPACE"]) / "run"
for path in run.glob("dante-*.yaml"):
    config = yaml.safe_load(path.read_text())
    config["ssh"]["ip_address"] = os.environ["HOST_PUBLIC_IP"]
    config.setdefault("tofu", {})["iac_directory"] = "/dante/iac"
    deploy = config["tasks"].get("deploy-nico")
    if deploy:
        deploy["install-nico-vm-prereqs"]["remote_vm_source_path"] = os.environ["REMOTE_VM_SOURCE_PATH"]
        dpf = deploy["prepare-nico-dpf"]["dpf"]
        dpf["mft_arm64_package_path"] = ""
        dpf["mft_host_package_path"] = ""
    path.write_text(yaml.safe_dump(config, sort_keys=False))
PY
```

The generator uses `--target-host` for both SSH and registry configuration;
changing only `ssh.ip_address` separates public management from private
registry access. An SSH loopback address is appropriate only when running
DANTE on the target with separately configured authentication. Never change
the registry to loopback: guests must reach it.

The DPF profile requires existing single-node MicroK8s, supplied by the EC2
bootstrap above. Create a workload bootstrap
configuration from the execution deploy file before running the full workload.
This example requires PyYAML and keeps the source checkout, registry, cluster,
and kubeconfig export stages only:

```bash
export DPF_WORKSPACE
python3 - <<'PY'
import copy
import os
from pathlib import Path
import yaml

run = Path(os.environ["DPF_WORKSPACE"]) / "run"
config = yaml.safe_load((run / "dante-deploy-nico-microk8s.yaml").read_text())
bootstrap = copy.deepcopy(config)
deploy = bootstrap["tasks"]["deploy-nico"]
deploy["vm_lifecycle"] = False
for group in ("dpf_lifecycle", "machine_a_tron_lifecycle", "simulator_site_lifecycle"):
    deploy[group] = {"enabled": False}
keep = {"checkout-nico-source", "deploy-nico-registry",
        "deploy-nico-microk8s", "export-nico-kubeconfig"}
for name, stage in deploy.items():
    if "-" in name and isinstance(stage, dict):
        stage["skip"] = name not in keep
deploy["deploy-nico-microk8s"]["install_if_missing"] = False
bootstrap["workflows"] = {"bootstrap-dpf-host": ["deploy-nico"]}
(run / "bootstrap.yaml").write_text(yaml.safe_dump(bootstrap, sort_keys=False))
PY
```

Use the generated README's Docker command, pointing `WORKSPACE` at the
execution directory, first with `--config bootstrap.yaml --workflow
bootstrap-dpf-host`. Keep the SSH key mounted read-only at its configured
path and publish the Visualizer as `127.0.0.1:8888:8888`. The DANTE image must
match the checkout used to prepare the workload. Before standard execution,
dry-run a validation copy with `global.exec_mode: dry-run`,
`global.block_on_exit: always`, and the Visualizer enabled. Close that
Visualizer before the next run.

After bootstrap succeeds, run `dante-deploy-nico-microk8s.yaml` with workflow
`deploy-nico-microk8s`, using the same README command. The original execution
profile retains `install_if_missing: false`; both stages reuse the ready host
cluster and DANTE adds its workload-specific networking and registry trust.
Check the MicroK8s pod CIDR matches
`prepare-nico-dpf.dpf.pod_cidr` (`10.1.0.0/16` by default). Keep the EC2 VPC
separate from that range and the modeled admin `192.168.49.0/24`, OOB
`192.168.50.0/24`, and fabric `10.120.0.0/24` networks. Run only one modeled
DPF lab per host. The initial image and firmware build can take hours.

The workflow's pass criteria are more specific than a successful EC2 boot:

| Stage | Evidence to retain |
| --- | --- |
| Build and preparation | Pinned source, native Arm images and charts, VM runtime readiness, matching registry and cluster configuration. |
| `prepare-nico-dpf` | Modeled firmware/CNI, ownership records, network configuration, and NICo values prepared. |
| `deploy-nico-vms` | All 13 guests, network/PXE checks, DPUCluster readiness, and BFB readiness. |
| `exercise-nico-machine-flow` | Three Expected Machines linked, DPF device/node/service readiness, and NICo machine readiness. |
| Teardown | Expected Machines removed, NICo/DPF services removed, guests stopped, and owned network attachments restored. |

Preserve `reports/<run-id>/` and actual task exits. The DPF profile intentionally
skips the generic `validate-nico` suite and uses its DPF lifecycle gates.
Report the stages that passed and any remaining failures; host provisioning
alone is not a DPF pass. The generator's experimental `--full-stack` profile
adds other DSX components and needs its own validation plan.

RMS is an optional additional integration. Use canonical
[`deploy-rms`](../Tasks/deploy-rms.md) after cluster bootstrap and before NICo,
then configure `prepare-nico-lab-config.rms.api_url` with the returned service
endpoint and the matching TLS policy. Preserve `NICO_SKIP_RMS: 'true'` in
NICo prerequisites so only DANTE owns the RMS release. Add a real Core-to-RMS
operation to the test plan; merely listing NICo inventory does not prove an
RMS call. This assembly remains an explicit workspace customization.

## Stop, resume, and remove the environment

First run the generated `destroy-nico-microk8s` workflow and verify DPF guests
and owned network attachments are removed. Its retention policy keeps
MicroK8s, images, source, registry, and VM tools for reuse. With separate RMS,
use `destroy-nico` phase `applications`, then guarded
[`destroy-rms`](../Tasks/destroy-rms.md), then `destroy-nico` phase
`infrastructure`; retain the ownership records until cleanup succeeds.
Do not terminate EC2 as a substitute for testing DANTE teardown.

```bash
python3 "$EC2_HELPER" stop --workspace "$EC2_WORKSPACE"
python3 "$EC2_HELPER" status --workspace "$EC2_WORKSPACE"
# Wait until every host reports "stopped" before starting it again.
python3 "$EC2_HELPER" start --workspace "$EC2_WORKSPACE"
python3 "$EC2_HELPER" status --workspace "$EC2_WORKSPACE"
# Wait until every host reports "running", then verify SSH and workload health.

# After saving required reports and completing workload cleanup:
python3 "$EC2_HELPER" plan --destroy --workspace "$EC2_WORKSPACE"
python3 "$EC2_HELPER" destroy --workspace "$EC2_WORKSPACE"
```

Stop and start select instance IDs from this workspace's state and verify
the account and deployment tags. They do not search for all EC2 instances.
These commands return after AWS accepts the request; use `status` to check
completion before the next lifecycle operation.
After start, reconnect and verify host, Docker, and retained cluster health
before reusing the workload. Destroy removes the stack's instances, root
disks, addresses, and network resources; review that saved plan. Keep state
and its backup until destruction is verified. Archive reports securely and
share only reviewed summaries, never private keys or generated credentials.
