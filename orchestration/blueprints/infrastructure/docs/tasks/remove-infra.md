# Remove Infrastructure Task

## Overview

The `remove-infra` task is responsible for cleaning up and removing infrastructure components across various environments. This task supports removal of NVCF functions and other infrastructure resources.

> **⚠️ PARTIAL DEPRECATION NOTICE**
> 
> The NVCF function removal functionality in this task has been **deprecated** and moved to a dedicated task:
> - For NVCF function deletion, use the [`destroy-nvcf-function`](destroy-nvcf-function.md) task
> 
> **Note**: The NVCF configuration still works and will automatically delegate to `destroy-nvcf-function`, but you will see deprecation warnings during execution.
> 
> See the [Migration Guide](#migration-guide) section below for detailed migration instructions.

## Configuration

The `remove-infra` task configuration is defined under the `tasks.remove-infra` section of your `dante.yaml` file.

```yaml
tasks:
  remove-infra:
    skip: false                    # Optional: Skip this task entirely
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |

## Examples

### Basic Infrastructure Removal

```yaml
global:
  environment: eks

tasks:
  remove-infra:
    # No additional configuration needed
```

### Skip Infrastructure Removal

```yaml
global:
  environment: noop

tasks:
  remove-infra:
    skip: true
```

## Output

The `remove-infra` task returns a `Result` object. Currently, this task does not return specific output values but performs cleanup operations and logs removal results.

**Note:** This task is primarily used for cleanup and does not return structured output data.

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service
- **MicroK8s** - MicroK8s local cluster
- **Generic K8s** - Generic Kubernetes cluster
- **NVCF** - NVIDIA Cloud Functions

## Related Tasks

- [`deploy-infra`](setup-infra.md) - Infrastructure deployment
- [`destroy-k8s`](destroy-k8s.md) - Kubernetes cluster cleanup
- [`destroy-nvcf-function`](destroy-nvcf-function.md) - NVCF function deletion (recommended for NVCF)

## Migration Guide

### Migrating from NVCF Removal

If you are currently using `remove-infra` with NVCF deployments, migrate to the dedicated `destroy-nvcf-function` task. When you run the deprecated configuration, you'll see deprecation warnings in the logs.

**Before (Deprecated):**
```yaml
global:
  environment: nvcf

tasks:
  setup-infra:
    nvcf:
      streaming_function_name: "my-function"
      streaming_container_image: "nvcr.io/my-org/my-image:latest"

workflows:
  destroy:
    - name: remove-infra
```

**After (Recommended):**
```yaml
global:
  environment: nvcf

tasks:
  create-nvcf-function:
    streaming_function_name: "my-function"
    streaming_container_image: "nvcr.io/my-org/my-image:latest"
  
  destroy-nvcf-function:
    function_name: "my-function"

workflows:
  deploy:
    - name: create-nvcf-function
    - name: deploy-nvcf-function
  
  destroy:
    - name: destroy-nvcf-function
```

See the [`destroy-nvcf-function` task documentation](destroy-nvcf-function.md) for complete configuration options.

### Benefits of Migration

Migrating to the dedicated `destroy-nvcf-function` task provides several benefits:

- **Clearer Intent**: Task name clearly indicates it destroys NVCF functions
- **Better Modularity**: Easier to compose workflows with single-purpose tasks
- **Idempotent Operation**: Safe to run multiple times without errors
- **Improved Error Handling**: Better error messages and debugging information
- **Enhanced Documentation**: Focused, detailed documentation for NVCF deletion
- **Backward Compatibility**: The deprecated configuration still works but delegates internally
