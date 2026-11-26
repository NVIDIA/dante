# Deploy EC2 Task

## Overview

The `deploy-ec2` task is responsible for deploying and configuring AWS EC2 instances using OpenTofu/Terraform. This task provisions EC2 infrastructure including security groups and SSH key configuration.

## Configuration

The `deploy-ec2` task configuration is defined under the `tasks.deploy-ec2` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-ec2:
    skip: false              # Optional: Skip this task entirely
    name: string             # Required: Name of the EC2 instance
    public_key: string       # Required: SSH public key for instance access
    allowed_cidrs:           # Required: List of CIDR blocks allowed to access
      - 10.0.0.0/8
      - 1.2.3.0/24
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `name` | string | - | Yes | Name of the EC2 instance |
| `public_key` | string | - | Yes | SSH public key for instance access |
| `allowed_cidrs` | list | - | Yes | List of CIDR blocks allowed to access the instance |

### Implementation Details

- Uses the `one_shots/aws/test-instance` Terraform module
- Requires the `tofu` client to be configured
- Creates security groups with the specified allowed CIDRs
- Manages EC2 instance state through Terraform/OpenTofu

## Examples

### Basic EC2 Instance Deployment

```yaml
tofu:
  binary_path: "/usr/local/bin/terraform"
  iac_directory: "./terraform"
  state_file: "./terraform.tfstate"

tasks:
  deploy-ec2:
    name: "dante-ec2-instance"
    public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB..."
    allowed_cidrs:
      - "10.0.0.0/24"
      - "192.168.1.0/24"
```

### Multiple CIDR Blocks

```yaml
tofu:
  binary_path: "/usr/local/bin/tofu"
  iac_directory: "./infrastructure"

tasks:
  deploy-ec2:
    name: "my-test-instance"
    public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAACAQDexample..."
    allowed_cidrs:
      - "10.0.0.0/8"
      - "172.16.0.0/12"
      - "192.168.0.0/16"
```

### Skip EC2 Deployment

```yaml
tasks:
  deploy-ec2:
    skip: true
```

## Output

The `deploy-ec2` task returns a `Result` object. Currently, this task does not return specific output values as infrastructure state is managed by Terraform/OpenTofu state files.

## Validation

The task performs validation on the following required fields:

- **name**: Must be provided. If missing, a suggestion is provided with an example value.
- **public_key**: Must be provided. If missing, a suggestion is provided with an example SSH public key.
- **allowed_cidrs**: Must be a non-empty list. If missing, a suggestion is provided with an example CIDR block.

## Error Handling

- Configuration validation failures provide suggestions for fixing the configuration
- Terraform/OpenTofu initialization errors are reported with descriptive messages
- Infrastructure deployment errors are propagated with detailed error information

## Related Tasks

- [`destroy-ec2`](destroy-ec2.md) - EC2 instance cleanup and teardown
- [`setup-infra`](setup-infra.md) - General infrastructure setup (supports multiple environments)
- [`remove-infra`](remove-infra.md) - General infrastructure cleanup

## Required Clients

The `deploy-ec2` task requires the following clients to be configured:

| Client | Description |
|--------|-------------|
| `tofu` | OpenTofu/Terraform client for infrastructure provisioning |

### Tofu Client Configuration

```yaml
tofu:
  binary_path: "/usr/local/bin/terraform"  # or "/usr/local/bin/tofu"
  iac_directory: "./terraform"              # Directory containing Terraform modules
  state_file: "./terraform.tfstate"         # Terraform state file location
```

See the Client documentation for details on configuring the tofu client.

## Workflow Example

A typical workflow combining EC2 deployment with other tasks:

```yaml
tofu:
  binary_path: "/usr/local/bin/terraform"
  iac_directory: "./infrastructure"

tasks:
  deploy-ec2:
    name: "dante-test-instance"
    public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB..."
    allowed_cidrs:
      - "10.0.0.0/24"

  # Additional tasks can follow
  validate-system:
    # ... validation configuration

workflows:
  deploy:
    - deploy-ec2
    - validate-system
```

## Notes

- The task uses the `one_shots/aws/test-instance` Terraform module for EC2 provisioning
- Ensure your AWS credentials are properly configured in your environment
- The `allowed_cidrs` parameter configures security group rules for SSH and other access
- Use [`destroy-ec2`](destroy-ec2.md) to clean up resources when no longer needed

