# Terraform Destroy Task

## Overview

The `terraform_destroy` task is responsible for destroying Terraform-managed infrastructure resources using the OpenTofu (formerly Terraform) binary. This task safely removes all resources defined in your Terraform configuration, effectively cleaning up your infrastructure.

This task is typically used in conjunction with the [Terraform Apply Task](terraform-apply.md) to manage the complete lifecycle of infrastructure resources. The destroy operation should be used carefully as it will permanently remove all resources managed by the specified Terraform configuration.

## Configuration

The `terraform_destroy` task configuration is defined under the `tasks.terraform_destroy` section of your `dante.yaml` file.

```yaml
tasks:
  terraform_destroy:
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

### Basic Infrastructure Cleanup

```yaml
global:
  environment: "aws"

tofu:
  binary_path: "terraform"

workflows:
  destroy:
    - name: terraform-destroy

tasks:
  terraform_destroy:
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

### EC2 Instance Cleanup

```yaml
global:
  environment: "noop"

tofu:
  binary_path: "terraform"

workflows:
  destroy:
    - name: terraform-destroy

tasks:
  terraform_destroy:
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

### Safe Cleanup Workflow

This example shows a safe cleanup workflow that removes applications before destroying infrastructure:

```yaml
global:
  environment: "aws"

tofu:
  binary_path: "/usr/local/bin/terraform"

workflows:
  cleanup:
    - name: remove_application    # Remove applications first
    - name: terraform_destroy     # Then destroy infrastructure

tasks:
  remove_application:
    # Application removal configuration
    skip: false

  terraform_destroy:
    iac_directory: "./iac/aws/application-stack"
    tfvars_file: "./environments/staging.tfvars"
    state_file: "./state/staging.tfstate"
    tfvars:
      - key: "environment"
        value: "staging"
      - key: "app_name"
        value: "dante-app"
```

## Workflow Integration

The `terraform_destroy` task is commonly used in cleanup and destruction workflows:

```yaml
workflows:
  cleanup:
    - name: remove_application   # Remove applications first
    - name: terraform_destroy    # Destroy infrastructure
    - name: validate_system      # Verify cleanup

  destroy:
    - name: terraform_destroy    # Direct infrastructure destruction
```

## Output

The `terraform_destroy` task returns a `Result` object. Currently, no specific output values are returned, but the task updates the Terraform state file to reflect the removed resources.

## Error Handling

The task will fail with descriptive error messages if:

- The `iac_directory` path does not exist or is malformed
- The `tfvars_file` path does not exist or is malformed
- Terraform initialization fails
- Terraform destroy operation fails

## Safety Considerations

⚠️ **Important**: The `terraform_destroy` task will permanently remove all resources managed by the specified Terraform configuration. Consider the following safety measures:

1. **Backup State**: Always backup your Terraform state files before running destroy operations
2. **Application Removal**: Remove applications and dependent resources before destroying infrastructure
3. **Environment Isolation**: Use separate state files for different environments to prevent accidental destruction
4. **Dry Run**: Consider running `terraform plan -destroy` manually first to review what will be destroyed
5. **Access Control**: Limit access to destroy workflows in production environments

## Related Tasks

- [Terraform Apply Task](terraform-apply.md) - Deploy infrastructure resources
- [Remove Infrastructure Task](remove-infra.md) - High-level infrastructure removal

## Best Practices

1. **Order of Operations**: Always remove applications and dependent resources before destroying infrastructure
2. **State Management**: Use separate state files for different environments to avoid conflicts
3. **Backup Strategy**: Regularly backup your Terraform state files and configurations
4. **Environment Isolation**: Use different variable files and state files for development, staging, and production
5. **Testing**: Test your destroy workflows in development environments first
6. **Documentation**: Document the resources that will be destroyed and their dependencies
7. **Monitoring**: Monitor the destroy process to ensure all resources are properly cleaned up
8. **Recovery Plan**: Have a recovery plan in case you need to restore infrastructure quickly 
