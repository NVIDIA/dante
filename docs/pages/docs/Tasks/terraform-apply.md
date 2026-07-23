# Terraform Apply Task

## Overview

The `terraform_apply` task is responsible for applying Terraform infrastructure configurations using the OpenTofu (formerly Terraform) binary. This task initializes and applies Terraform modules with specified variables and configuration files, creating or updating infrastructure resources.

This task is typically used in conjunction with the [Terraform Destroy Task](terraform-destroy.md) to manage the complete lifecycle of infrastructure resources.

## Configuration

The `terraform_apply` task configuration is defined under the `tasks.terraform_apply` section of your `dante.yaml` file.

```yaml
tasks:
  terraform_apply:
    skip: false                    # Optional: Skip this task entirely
    iac_directory: "./iac-module"  # Required: Path to Terraform module directory
    tfvars_file: "./terraform.tfvars"  # Required: Path to Terraform variables file
    state_file: "./terraform.tfstate"  # Optional: Path to Terraform state file
    tfvars:                        # Optional: Additional Terraform variables
      - key: "environment"
        value: "production"
      - key: "instance_count"
        value: "3"
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `iac_directory` | string | - | **Yes** | Path to the Terraform module directory containing `.tf` files |
| `tfvars_file` | string | - | **Yes** | Path to the Terraform variables file (`.tfvars`) |
| `state_file` | string | `terraform.tfstate` | No | Path to the Terraform state file for tracking resource state |
| `tfvars` | list of KVP | `[]` | No | Additional Terraform variables as key-value pairs |

### TFVars Structure

The `tfvars` parameter accepts a list of key-value pairs that will be passed to Terraform as command-line variables:

```yaml
tfvars:
  - key: "environment"
    value: "production"
  - key: "instance_type"
    value: "t3.medium"
  - key: "vpc_cidr"
    value: "10.0.0.0/16"
```

## Examples

### Basic Infrastructure Deployment

```yaml
global:
  environment: "aws"

tofu:
  binary_path: "terraform"

workflows:
  deploy:
    - name: terraform-apply

tasks:
  terraform_apply:
    iac_directory: "./iac/aws/eks-cluster"
    tfvars_file: "./environments/prod.tfvars"
    state_file: "./state/prod.tfstate"
    tfvars:
      - key: "cluster_name"
        value: "dante-prod-cluster"
      - key: "node_count"
        value: "3"
      - key: "instance_type"
        value: "t3.medium"
```

### EC2 Instance Deployment

```yaml
global:
  environment: "noop"

tofu:
  binary_path: "/usr/local/bin/terraform"

workflows:
  deploy:
    - name: terraform-apply

tasks:
  terraform_apply:
    iac_directory: "./iac/aws/ec2-instance"
    tfvars_file: "./terraform.tfvars"
    tfvars:
      - key: "name"
        value: "dante-web-server"
      - key: "instance_type"
        value: "t2.micro"
      - key: "public_key"
        value: "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAB..."
      - key: "allowed_cidrs"
        value: '["10.0.0.0/24", "192.168.1.0/24"]'
```

### Complete Infrastructure Lifecycle Example

This example shows how to use both `terraform_apply` and `terraform_destroy` tasks together in a complete workflow:

```yaml
global:
  environment: "aws"

tofu:
  binary_path: "terraform"

workflows:
  deploy:
    - name: terraform-apply
  destroy:
    - name: terraform-destroy

tasks:
  terraform_apply:
    iac_directory: "./iac/aws/vpc-and-subnets"
    tfvars_file: "./environments/dev.tfvars"
    state_file: "./state/dev.tfstate"
    tfvars:
      - key: "environment"
        value: "development"
      - key: "vpc_cidr"
        value: "10.0.0.0/16"
      - key: "azs"
        value: '["us-west-2a", "us-west-2b"]'

  terraform_destroy:
    iac_directory: "./iac/aws/vpc-and-subnets"
    tfvars_file: "./environments/dev.tfvars"
    state_file: "./state/dev.tfstate"
    tfvars:
      - key: "environment"
        value: "development"
      - key: "vpc_cidr"
        value: "10.0.0.0/16"
      - key: "azs"
        value: '["us-west-2a", "us-west-2b"]'
```

## Workflow Integration

The `terraform_apply` task is commonly used in deployment workflows:

```yaml
workflows:
  deploy:
    - name: validate_system      # Validate system requirements first
    - name: terraform_apply      # Deploy infrastructure
    - name: deploy_application   # Deploy applications on infrastructure
    - name: validate_application # Validate deployment

  destroy:
    - name: remove_application   # Remove applications first
    - name: terraform_destroy    # Destroy infrastructure
```

## Output

The `terraform_apply` task returns a `Result` object. Currently, no specific output values are returned, but the task updates the Terraform state file with the current resource state.

## Error Handling

The task will fail with descriptive error messages if:

- The `iac_directory` path does not exist or is malformed
- The `tfvars_file` path does not exist or is malformed
- Terraform initialization fails
- Terraform apply operation fails

## Related Tasks

- [Terraform Destroy Task](terraform-destroy.md) - Clean up infrastructure resources
- [Setup Infrastructure Task](setup-infra.md) - High-level infrastructure deployment
- [Deploy K8s Task](deploy-k8s.md) - Kubernetes cluster deployment

## Best Practices

1. **State Management**: Use separate state files for different environments to avoid conflicts
2. **Variable Organization**: Keep environment-specific variables in separate `.tfvars` files
3. **Workflow Order**: Always run `terraform_apply` before deploying applications that depend on the infrastructure
4. **Cleanup**: Use the corresponding `terraform_destroy` task to clean up resources when they're no longer needed
5. **Version Control**: Commit your Terraform configurations and variable files to version control
6. **Testing**: Test your Terraform configurations in a development environment before applying to production 
