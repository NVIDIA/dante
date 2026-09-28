# Provision NemoClaw VM

## Overview

The `provision-nemoclaw-vm` task provisions a VM for NemoClaw through OpenTofu. The current implementation supports AWS only and defaults to the dedicated `iac/one_shots/aws/nemoclaw-vm` module.

For AWS, the built-in NemoClaw VM module creates or reuses one shared NemoClaw VPC and public subnet in the target account, then provisions the per-run EC2 instance, key pair, and security group inside that shared network. It uses the AWS official `Deep Learning Base OSS Nvidia Driver GPU AMI (Ubuntu 24.04)` x86_64 DLAMI and defaults to `g5.4xlarge`.

The task initializes the OpenTofu module, plans and applies it with the resolved variables, and then reads the module outputs to capture public IP, private IP, instance ID, and SSM target metadata for later tasks. When SSM is enabled, Dante can open an AWS Session Manager port-forward to the VM's SSH port and publish the loopback endpoint for all later NemoClaw tasks, so the VM does not need direct TCP/22 access from the operator network. When `public_key` is omitted, Dante generates a workspace-local keypair under `$WORKSPACE/.dante/ssh`; SSH-based tasks automatically try those workspace keys before falling back to password auth, and `deprovision-nemoclaw-vm` reads the matching public key from `.dante/ssh` when its own `public_key` field is empty.

Each run writes a metrics artifact to `$WORKSPACE/.dante/nemoclaw/provision/metrics.json` and publishes the same scalar metrics into Dante's report `stats.json`. The artifact records OpenTofu phase durations, requested capacity, network outputs, SSM tunnel startup timing when used, SSH readiness status, idempotency hints from the plan output, and a best-effort boot-time capacity snapshot collected over the selected SSH endpoint.

The task also emits OpenTofu stdout/stderr, Tofu output JSON, SSH readiness probes, actual-capacity probe output, and provision metrics into Dante's `log.json` as `DEBUG` entries so the report visualizer can expose the full diagnostic trail when Debug logs are enabled.

## Configuration

The `provision-nemoclaw-vm` task configuration is defined under the `tasks.provision-nemoclaw-vm` section of your provider YAML file.

Default local workspace: `$HOME/nemoclaw_workspace`

Keep cloud credential material out of provider YAML files. Mount the host AWS config directory into the Dante container, then select the profile and region from the top-level `aws:` block in `dante.yaml`. Mounting the whole `$HOME/.aws` directory keeps AWS SSO and CLI cache files available to Terraform/OpenTofu. The legacy `csp_credentials_file` field is still accepted for older workspaces, but new CSP workspaces should prefer the mounted AWS config path. GCP and Azure are not supported by this task today; when added, they should follow the same model by mounting the provider config store and putting only project, account, subscription, tenant, and region selectors in the workflow file.

For concurrent VM provisions, use a separate workspace or state file per VM. The default AWS module appends a stateful timestamp suffix to `name`, but that generated suffix is stored in the OpenTofu state for that workspace.

```yaml
tasks:
  provision-nemoclaw-vm:
    skip: false
    provider: "aws"
    iac_module: ""
    state_file: ""
    tfvars_file: ""
    name: "nemoclaw-vm"
    public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB..."
    allowed_cidrs:
      - "203.0.113.10/32"
    instance_type: "g5.4xlarge"
    ssh_readiness_timeout_seconds: 600
    ssh_connection_method: "auto"
    ssm_local_host: "127.0.0.1"
    ssm_local_port: 0
    ssm_remote_port: 22
    ssm_tunnel_timeout_seconds: 300
    tfvars:
      - key: "enable_ssm"
        value: "true"
      - key: "associate_public_ip_address"
        value: "false"
      - key: "create_ssm_vpc_endpoints"
        value: "true"
      - key: "create_nat_gateway"
        value: "true"
      - key: "region"
        value: "us-west-2"
    tags:
      - key: "managed-by"
        value: "dante"
      - key: "service"
        value: "nemoclaw"
```

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | If true, skip this task |
| `provider` | string | `"aws"` | No | Cloud provider. Only `aws` is currently supported |
| `iac_module` | string | `""` | No | Optional OpenTofu module path. Defaults to `one_shots/aws/nemoclaw-vm` for AWS |
| `state_file` | string | `""` | No | Optional override for the tofu state file used by this task |
| `tfvars_file` | string | `""` | No | Optional tfvars file passed to OpenTofu |
| `csp_credentials_file` | string | `""` | No | Legacy optional workspace-local env file containing AWS environment variables for the OpenTofu run. New workspaces should prefer top-level `aws.profile`, `aws.region`, `aws.sdk_load_config`, and `aws.shared_config_file` with the host `$HOME/.aws` directory mounted into the container |
| `name` | string | - | Yes | Base name passed to the OpenTofu module. The default AWS module appends a stable UTC timestamp suffix stored in state, for example `nemoclaw-vm-20260505173422` |
| `public_key` | string | generated in `.dante/ssh` | No | SSH public key passed to the Terraform module |
| `allowed_cidrs` | list | transport-dependent | No | CIDR blocks passed to the Terraform module. When omitted with explicit `aws-ssm` transport, Dante passes an empty list and opens no inbound CIDRs. Other transports auto-detect the current client public IP; the default module also includes CIDRs from `allowed_cidrs.json` if that file is populated |
| `instance_type` | string | `"g5.4xlarge"` | No | AWS EC2 instance type passed to the Terraform module |
| `ssh_readiness_timeout_seconds` | integer | `600` | No | Maximum seconds to wait for SSH to become reachable after provisioning the VM |
| `ssh_connection_method` | string | `"auto"` | No | SSH transport published for later tasks. `auto` uses AWS SSM when the VM publishes an SSM target, otherwise direct public SSH. Use `direct` to force TCP SSH or `aws-ssm` to require Session Manager |
| `ssm_local_host` | string | `"127.0.0.1"` | No | Local bind host for the AWS SSM SSH tunnel |
| `ssm_local_port` | integer | `0` | No | Local bind port for the AWS SSM SSH tunnel. `0` lets Dante choose an available port |
| `ssm_remote_port` | integer | `22` | No | Remote VM SSH port reached through AWS SSM |
| `ssm_tunnel_timeout_seconds` | integer | `300` | No | Maximum seconds to wait for the AWS SSM tunnel to become reachable |
| `tags` | list | `[]` | No | Additional AWS resource tags applied to the VPC, subnet, internet gateway, route table, security groups, key pair, and VM |
| `tfvars` | list | `[]` | No | Additional Terraform variables passed to the module as key-value pairs |

## Default AWS Module Network Options

The built-in `one_shots/aws/nemoclaw-vm` module opens the configured `allowed_cidrs` to TCP ports commonly used by the NemoClaw workflow: SSH `22`, HTTP `80`, HTTPS `443`, vLLM/NIM `8000`, Dante streamer `8080`, Dante signaling proxy `8844`, Dante report visualizer `8888`, Ollama `11434`, and OpenClaw dashboard `18789`.

The same module also exposes optional private-access variables through `tfvars`:

| Terraform variable | Default | Description |
|--------------------|---------|-------------|
| `associate_public_ip_address` | `true` | Assign a public IP to the EC2 instance. Set `false` when DANTE will access the VM through SSM or another private path |
| `enable_ssm` | `false` | Attach an SSM-capable instance profile. If `iam_instance_profile_name` is empty, the module creates one with `AmazonSSMManagedInstanceCore` |
| `iam_instance_profile_name` | `""` | Existing IAM instance profile to attach when `enable_ssm` is true |
| `create_ssm_vpc_endpoints` | `false` | Create private Interface VPC endpoints for `ssm`, `ssmmessages`, and `ec2messages` |
| `create_nat_gateway` | `false` | Create NAT egress for private instances that still need package, container, or model downloads |
| `private_subnet_cidr` | `"10.0.1.0/24"` | CIDR for the private subnet used when `associate_public_ip_address` is false |
| `manage_private_network` | `true` | Allow the module to create the private subnet, route table, and NAT egress. The module creates them only when a shared private subnet/route table is not already present and otherwise reuses the discovered one, so a private network leaked by a prior hard-killed run does not conflict on `private_subnet_cidr`. Set `false` to require and reuse an existing private network without ever creating it |
| `ingress_tcp_ports` | NemoClaw workflow ports | TCP ports opened from `allowed_cidrs` |
| `root_volume_size` | `200` | Root EBS volume size in GiB. Increase through `tfvars` for large local model caches and engine artifacts |
| `ami_architecture` | `""` | Optional AMI architecture filter passed to EC2 image discovery |

When SSM is enabled and `ssh_connection_method` is `auto` or `aws-ssm`, `provision-nemoclaw-vm` starts an AWS SSM local port forward to remote SSH port `22`, verifies SSH through that loopback endpoint, and stores the loopback endpoint in the task result `hostname`. Later tasks such as `deploy-openshell`, `deploy-vllm`, `deploy-nim`, `deploy-ollama`, `deploy-nemoclaw`, `validate-nemoclaw`, `agent-eval`, `aiperf`, and destroy tasks then keep using the normal `provision-nemoclaw-vm` result without needing direct public SSH.

When `ssh_connection_method` is explicitly `aws-ssm` and `allowed_cidrs` is omitted, Dante passes an empty CIDR list to the module, so the VM security group has no inbound rules. Set `allowed_cidrs` explicitly only when an additional direct network path is required.

The Dante runtime image includes the AWS CLI and `session-manager-plugin` for this path. The AWS credentials used by Dante must be allowed to call `ssm:StartSession` against the target instance, and the EC2 instance profile must allow the managed instance to register with Systems Manager.

SSM VPC endpoints with private DNS require the target VPC to have both DNS support and DNS hostnames enabled. The built-in module enables those attributes when it creates the shared VPC. If the module reuses an older shared VPC that lacks those attributes, set `create_ssm_vpc_endpoints=false` and use `create_nat_gateway=true`, or update the VPC DNS attributes before enabling private SSM endpoints.

When `associate_public_ip_address` is `false` and SSM is not enabled, `provision-nemoclaw-vm` skips direct public SSH readiness and records `private_ip`, `instance_id`, and `ssm_target` in the task result and metrics. Use `connect-nemoclaw-vm` after provisioning only when the machine running Dante has a private network, bastion, SSM-backed SSH, or equivalent path to the VM.

## Example

```yaml
tofu:
  binary_path: "tofu"
  iac_directory: "/iac"
  state_file: "terraform.tfstate"

aws:
  region: "us-west-2"
  profile: "default"
  sdk_load_config: true
  shared_config_file: "/root/.aws/config"

tasks:
  provision-nemoclaw-vm:
    provider: "aws"
    name: "nemoclaw-vm"
    public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB..."
    allowed_cidrs:
      - "203.0.113.10/32"
    instance_type: "g5.4xlarge"
    tags:
      - key: "managed-by"
        value: "dante"
      - key: "service"
        value: "nemoclaw"

workflow:
  - provision-nemoclaw-vm
```

## Run

From `src/dante`:

```bash
go run . execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --task provision-nemoclaw-vm
```

For local containerized runs, make sure `$HOME/.aws/config` contains the profile named by `aws.profile`, then mount `$HOME/.aws` into the container so AWS SSO cache files are available.

Configure `global.block_on_exit: always` and enable the Visualizer in the
workspace YAML. The container example assumes Visualizer host `0.0.0.0` and
port `8888`; match both published ports to the YAML when using another port.
Stop the runner explicitly after inspecting its report.

Containerized run from the repository root:

```bash
docker build --progress=plain -t dante-local-run -f Dockerfile.dante . && \
  docker run --rm \
    --name dante-local-run \
    --publish 127.0.0.1:8888:8888 \
    -v "$HOME/.aws:/root/.aws:ro" \
    -v "$HOME/nemoclaw_workspace:/workspace" \
    dante-local-run \
    execute --workspace /workspace --config dante-ollama-nemoclaw.yaml --task provision-nemoclaw-vm
```

## Result

The task records:

- `name`
- `public_ip`
- `private_ip`
- `hostname`
- `ssh_connection_method`
- `ssh_host`
- `ssh_port`
- `instance_id`
- `ssm_target`
- `ssm_enabled`
- `associate_public_ip_address`
- `iac_module`
- `state_file`
- `metrics`

If Dante generated the SSH keypair, the private key remains in the workspace under `.dante/ssh`. Containerized workflows only need the workspace mounted at `/workspace` for later NemoClaw deploy or destroy tasks to find it.

The metrics JSON includes:

- phase durations for `tofu_init`, `plan`, `apply`, `output_parsing`, `ssm_ssh_tunnel` when used, and `ssh_readiness`
- requested provider, region, instance type, and optional capacity keys from `tfvars`
- network outputs such as public IP, private IP, hostname, instance ID, SSM target, allowed CIDRs, SSH readiness status, SSH readiness timeout, and SSH ready time
- actual CPU, RAM, disk, GPU, VRAM, driver, and CUDA details when SSH collection succeeds
- idempotency status inferred from the OpenTofu plan summary
- failure phase, error tail, and recoverability guidance on failure

## Related Tasks

- `deprovision-nemoclaw-vm` - Destroys the same OpenTofu-managed VM
- `deploy-openshell` - Installs the OpenShell version NemoClaw should use on the provisioned host
- `deploy-nemoclaw` - Runs the raw NemoClaw install on the provisioned host over SSH
- `validate-nemoclaw` - Runs Dante post-install validation after NemoClaw deploy
- `agent-eval` - Runs task-efficacy checks through the provisioned host endpoint
