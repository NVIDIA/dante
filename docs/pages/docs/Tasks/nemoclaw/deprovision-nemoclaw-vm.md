# Deprovision NemoClaw VM

## Overview

The `deprovision-nemoclaw-vm` task tears down a VM created for NemoClaw through OpenTofu. The current implementation supports AWS only and defaults to the dedicated `iac/one_shots/aws/nemoclaw-vm` module.

For AWS, the built-in NemoClaw VM module preserves the shared NemoClaw VPC and subnet, and deprovision removes only the per-run EC2 instance, key pair, and security group from that shared network. It uses the AWS official `Deep Learning Base OSS Nvidia Driver GPU AMI (Ubuntu 24.04)` x86_64 DLAMI and defaults to `g5.4xlarge`.

The task initializes the OpenTofu module and runs `destroy` with the input variables needed by the module so it can remove the VM and its related infrastructure from the shared state file. When `public_key` is omitted, Dante reads the workspace-local key written by `provision-nemoclaw-vm` at `$WORKSPACE/.dante/ssh/<name>_id_ed25519.pub`.

The task emits OpenTofu stdout/stderr and state-list diagnostics into Dante's `log.json` as `DEBUG` entries so the report visualizer can show the full destroy trail without requiring local log files.

## Configuration

The `deprovision-nemoclaw-vm` task configuration is defined under the `tasks.deprovision-nemoclaw-vm` section of your provider YAML file.

Default local workspace: `$HOME/nemoclaw_workspace`

Keep cloud credential material out of provider YAML files. Mount the host AWS config directory into the Dante container, then select the profile and region from the top-level `aws:` block in `dante.yaml`. Mounting the whole `$HOME/.aws` directory keeps AWS SSO and CLI cache files available to Terraform/OpenTofu. The legacy `csp_credentials_file` field is still accepted for older workspaces, but new CSP workspaces should prefer the mounted AWS config path. GCP and Azure are not supported by this task today; when added, they should follow the same model by mounting the provider config store and putting only project, account, subscription, tenant, and region selectors in the workflow file.

Use the same workspace or state file that was used for provision. The default AWS module stores the generated timestamp suffix in that state and uses it again during deprovision.

```yaml
tasks:
  deprovision-nemoclaw-vm:
    skip: false
    provider: "aws"
    iac_module: ""
    state_file: ""
    tfvars_file: ""
    name: "nemoclaw-vm"
    public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB..."
    instance_type: "g5.4xlarge"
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
| `name` | string | - | Yes | Base name passed to the OpenTofu module. For the default AWS module, the generated timestamp suffix is read from the same state used during provision |
| `public_key` | string | read from `.dante/ssh` | No | SSH public key passed to the Terraform module. When omitted, Dante reads the workspace key written by `provision-nemoclaw-vm` |
| `allowed_cidrs` | list | `[]` | No | Optional CIDR blocks passed to the Terraform module. When omitted, Dante leaves the Terraform variable unset so the module can use its defaults during destroy |
| `instance_type` | string | `"g5.4xlarge"` | No | AWS EC2 instance type passed to the Terraform module |
| `tags` | list | `[]` | No | Additional AWS resource tags applied to the VPC, subnet, internet gateway, route table, security groups, key pair, and VM |
| `tfvars` | list | `[]` | No | Additional Terraform variables passed to the module as key-value pairs |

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

tasks:
  deprovision-nemoclaw-vm:
    provider: "aws"
    name: "nemoclaw-vm"
    public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB..."
    instance_type: "g5.4xlarge"
    tags:
      - key: "managed-by"
        value: "dante"
      - key: "service"
        value: "nemoclaw"

workflow:
  - deprovision-nemoclaw-vm
```

## Run

From `src/dante`:

```bash
go run . execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --task deprovision-nemoclaw-vm
```

With `shared_config_file` unset, AWS uses the current user's standard `$HOME/.aws/config` path. For local containerized runs, mount `$HOME/.aws` into the container so the same profile, credentials, and AWS SSO cache files are available under `/root/.aws`.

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
    execute --workspace /workspace --config dante-ollama-nemoclaw.yaml --task deprovision-nemoclaw-vm
```

## Result

The task records:

- `name`
- `iac_module`
- `state_file`

## Related Tasks

- `provision-nemoclaw-vm` - Applies the OpenTofu module to provision the VM
- `destroy-nemoclaw` - Removes the NemoClaw install from the host before VM teardown
- `destroy-openshell` - Removes OpenShell binaries installed by Dante before VM teardown when desired
