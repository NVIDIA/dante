# Destroy EC2 Task

## Overview

The `destroy-ec2` task is responsible for cleaning up and removing AWS EC2 instances that were previously deployed with the `deploy-ec2` task. This task uses OpenTofu/Terraform to destroy EC2 infrastructure including instances and associated security groups.

## Configuration

The `destroy-ec2` task configuration is defined under the `tasks.destroy-ec2` section of your `dante.yaml` file.

```yaml
tasks:
  destroy-ec2:
    skip: false              # Optional: Skip this task entirely
    name: string             # Required: Name of the EC2 instance to destroy
    public_key: string       # Required: SSH public key (must match deployment)
    allowed_cidrs:           # Required: List of CIDR blocks (must match deployment)
      - 10.0.0.0/8
      - 1.2.3.0/24
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `name` | string | - | Yes | Name of the EC2 instance to destroy |
| `public_key` | string | - | Yes | SSH public key (must match the deployment configuration) |
| `allowed_cidrs` | list | - | Yes | List of CIDR blocks (must match the deployment configuration) |

### Implementation Details

- Uses the `one_shots/aws/test-instance` Terraform module
- Requires the `tofu` client to be configured
- Destroys EC2 instances and associated security groups
- Configuration parameters must match those used during deployment

## Examples

### Basic EC2 Instance Destruction

```yaml
tofu:
  binary_path: "/usr/local/bin/terraform"
  iac_directory: "./terraform"
  state_file: "./terraform.tfstate"

tasks:
  destroy-ec2:
    name: "dante-ec2-instance"
    public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB..."
    allowed_cidrs:
      - "10.0.0.0/24"
      - "192.168.1.0/24"
```

### Matching Deployment Configuration

```yaml
tofu:
  binary_path: "/usr/local/bin/tofu"
  iac_directory: "./infrastructure"

tasks:
  destroy-ec2:
    # These parameters must match the deploy-ec2 configuration
    name: "my-test-instance"
    public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAACAQDexample..."
    allowed_cidrs:
      - "10.0.0.0/8"
      - "172.16.0.0/12"
      - "192.168.0.0/16"
```

### Skip EC2 Destruction

```yaml
tasks:
  destroy-ec2:
    skip: true
```

## Output

The `destroy-ec2` task returns a `Result` object. Currently, this task does not return specific output values as the cleanup operation is performed through Terraform/OpenTofu.

**Note:** This task is primarily used for cleanup and does not return structured output data.

## Validation

The task performs validation on the following required fields:

- **name**: Must be provided. If missing, a suggestion is provided with an example value.
- **public_key**: Must be provided. If missing, a suggestion is provided with an example SSH public key.
- **allowed_cidrs**: Must be a non-empty list. If missing, a suggestion is provided with an example CIDR block.

## Error Handling

- Configuration validation failures provide suggestions for fixing the configuration
- Terraform/OpenTofu initialization errors are reported with descriptive messages
- Infrastructure destruction errors are propagated with detailed error information
- If the infrastructure doesn't exist, Terraform/OpenTofu will handle it gracefully

## Related Tasks

- [`deploy-ec2`](deploy-ec2.md) - EC2 instance deployment
- [`remove-infra`](remove-infra.md) - General infrastructure cleanup (supports multiple environments)
- [`setup-infra`](setup-infra.md) - General infrastructure setup

## Required Clients

The `destroy-ec2` task requires the following clients to be configured:

| Client | Description |
|--------|-------------|
| `tofu` | OpenTofu/Terraform client for infrastructure destruction |

### Tofu Client Configuration

```yaml
tofu:
  binary_path: "/usr/local/bin/terraform"  # or "/usr/local/bin/tofu"
  iac_directory: "./terraform"              # Directory containing Terraform modules
  state_file: "./terraform.tfstate"         # Terraform state file location
```

See the Client documentation for details on configuring the tofu client.

## Workflow Example

A typical workflow combining EC2 destruction with other cleanup tasks:

```yaml
tofu:
  binary_path: "/usr/local/bin/terraform"
  iac_directory: "./infrastructure"

tasks:
  destroy-ec2:
    name: "dante-test-instance"
    public_key: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB..."
    allowed_cidrs:
      - "10.0.0.0/24"

  # Additional cleanup tasks can follow
  remove-infra:
    # ... cleanup configuration

workflows:
  cleanup:
    - remove-infra
    - destroy-ec2
```

## Notes

- The task uses the `one_shots/aws/test-instance` Terraform module for EC2 destruction
- Ensure your AWS credentials are properly configured in your environment
- Configuration parameters (name, public_key, allowed_cidrs) **must match** those used during deployment
- The Terraform/OpenTofu state file must be accessible to properly destroy resources
- If resources were manually deleted, Terraform/OpenTofu will update its state accordingly

