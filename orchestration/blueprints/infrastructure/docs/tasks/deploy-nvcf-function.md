# Deploy NVCF Function Task

## Overview

The `deploy-nvcf-function` task is responsible for deploying NVIDIA Cloud Functions (NVCF) to specified infrastructure. This task manages the deployment specifications including instance types, GPU configurations, scaling parameters, and target regions or clusters.

## Configuration

The `deploy-nvcf-function` task configuration is defined under the `tasks.deploy-nvcf-function` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-nvcf-function:
    function_id: string
    version_id: string
    deployment_specification:
      instance_type: string
      gpu: string
      min_instances: string
      max_instances: string
      max_request_concurrency: integer
      regions: []
      clusters: []
      attributes: []
    skip: false
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `function_id` | string | - | No | The ID of the NVCF function to deploy. If not provided, will be taken from `create-nvcf-function` task results |
| `version_id` | string | - | No | The version of the function to deploy. If not provided, will be taken from `create-nvcf-function` task results |
| `deployment_specification` | object | - | Yes | Specifications for deploying the function |
| `skip` | boolean | `false` | No | When set to `true`, the task is skipped |

### Deployment Specification

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `instance_type` | string | - | Yes | The instance type to use for deployment (e.g., `DGX-CLOUD.GPU.L40_1x`, `AWS.GPU.L4_1x`) |
| `gpu` | string | - | Yes | The GPU type to use for deployment (e.g., `L40`, `L4`, `A10G`) |
| `min_instances` | string | `"0"` | No | Minimum number of instances to deploy |
| `max_instances` | string | `"1"` | No | Maximum number of instances to deploy |
| `max_request_concurrency` | integer | `1` | No | Maximum number of concurrent requests per instance |
| `regions` | list | `[]` | No | Regions to deploy to (e.g., `["us-west-1"]`) |
| `clusters` | list | `[]` | No | Clusters to deploy to (e.g., `["your-nvcf-cluster"]`) |
| `attributes` | list | `[]` | No | Attributes required for deployment |

## Prerequisites

- **NGC API Key**: Required for NVCF API access
- **NGC Organization**: Required for function deployment
- **NVCF Function**: Function must be created first (use `create-nvcf-function` task)

## Examples

### Basic NVCF Deployment

```yaml
global:
  environment: nvcf

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"

tasks:
  create-nvcf-function:
    streaming_function_name: "my-function"
    streaming_container_image: "nvcr.io/my-org/my-image:latest"
  
  deploy-nvcf-function:
    deployment_specification:
        instance_type: "DGX-CLOUD.GPU.L40_1x"
        gpu: "L40"
        min_instances: "2"
        max_instances: "2"
        clusters: ["your-nvcf-cluster"]
```

### AWS Region Deployment

```yaml
tasks:
  deploy-nvcf-function:
    deployment_specification:
        instance_type: "AWS.GPU.L4_1x"
        gpu: "L4"
        min_instances: "1"
        max_instances: "5"
        max_request_concurrency: 3
        regions: ["us-west-1", "us-east-1"]
```

### BYOC Cluster Deployment

```yaml
global:
  environment: nvcf-byoc

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"

tasks:
  deploy-nvcf-function:
    deployment_specification:
        instance_type: "AWS.GPU.L4_1x"
        gpu: "L4"
        min_instances: "1"
        max_instances: "1"
        clusters: null  # Set via environment variable

workflows:
  deploy:
    - name: create-nvcf-function
    - name: deploy-nvcf-function
```

**Environment Variable:**
```bash
export DANTE_TASKS_DEPLOYNVCFFUNCTION_DEPLOYMENTSPECIFICATION_CLUSTERS="my-byoc-cluster-name"
```

### Using Explicit Function/Version IDs

```yaml
tasks:
  deploy-nvcf-function:
    function_id: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
    version_id: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
    deployment_specification:
        instance_type: "DGX-CLOUD.GPU.L40_1x"
        gpu: "L40"
        min_instances: "1"
        max_instances: "1"
```

### Skip Deployment

```yaml
tasks:
  deploy-nvcf-function:
    skip: true
```

## Output

The `deploy-nvcf-function` task returns a `Result` object:

| Field | Type | Description |
|-------|------|-------------|
| `tls_enabled` | boolean | Whether TLS is enabled for the deployment |

## Behavior

1. **Function ID Resolution**: If `function_id` and `version_id` are not provided, they are automatically retrieved from the `create-nvcf-function` task results
2. **Deployment Validation**: The task validates deployment specifications with the NVCF API before proceeding
3. **Existing Deployment Check**: Checks if a deployment already exists and skips if specifications match
4. **Deployment Creation**: Creates a new deployment with the specified configuration
5. **Status Monitoring**: Waits for the deployment to reach an active state before completing
6. **Idempotent**: Running the task multiple times with the same configuration is safe

## Related Tasks

- `create-nvcf-function` - Creates the NVCF function to be deployed
- `destroy-nvcf-function` - Removes deployed NVCF functions
- `validate-kas` - Validates KAS (Kit App Streaming) deployments
- `deploy-application` - Legacy task that delegates to this task for NVCF deployments (deprecated)

## Migration from deploy-application

If you are currently using `deploy-application` with NVCF configuration, migrate to this task:

**Before:**
```yaml
tasks:
  deploy-application:
    nvcf:
      deployment_specifications:
        - instance_type: "DGX-CLOUD.GPU.L40_1x"
          gpu: "L40"
          min_instances: "2"
          max_instances: "2"
```

**After:**
```yaml
tasks:
  deploy-nvcf-function:
    deployment_specification:
        instance_type: "DGX-CLOUD.GPU.L40_1x"
        gpu: "L40"
        min_instances: "2"
        max_instances: "2"
```

## Troubleshooting

### Function Not Found

If you see an error about the function not being found, ensure that:
- The `create-nvcf-function` task has run successfully before this task
- Or you have provided explicit `function_id` and `version_id` parameters

### Deployment Validation Failed

If deployment validation fails, check:
- Instance type is valid for your NGC organization
- GPU type matches the instance type
- Cluster names are correct and accessible
- Regions are supported for your configuration

### Deployment Timeout

If the deployment times out:
- Check the NVCF console for deployment status
- Verify that the specified clusters/regions have available capacity
- Increase the deployment timeout in your configuration if needed
