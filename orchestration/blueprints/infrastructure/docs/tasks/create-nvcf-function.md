# Create NVCF Function Task

## Overview

The `create-nvcf-function` task is responsible for creating and configuring NVIDIA Cloud Functions (NVCF) streaming functions. This task creates an NVCF streaming function using the REST API and optionally starts a local proxy server for testing.

## Configuration

The `create-nvcf-function` task configuration is defined under the `tasks.create-nvcf-function` section of your `dante.yaml` file.

```yaml
tasks:
  create-nvcf-function:
    streaming_function_name: string
    streaming_server_port: 49100
    control_server_port: 8011
    streaming_container_image: string
    container_environment:
      - key: ENV_VAR_NAME
        value: "env_var_value"
    function_id: string
    version_id: string
    skip: false
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `streaming_function_name` | string | - | Yes | Name of the NVCF streaming function to create |
| `streaming_server_port` | integer | `49100` | No | Port for the streaming server |
| `control_server_port` | integer | `8011` | No | Port for the control server |
| `streaming_container_image` | string | - | Yes | Container image for the streaming function |
| `container_environment` | list | `[]` | No | List of environment variables for the container |
| `function_id` | string | - | No | Use existing function ID instead of creating new one |
| `version_id` | string | - | No | Use existing version ID instead of creating new one |
| `skip` | boolean | `false` | No | When set to `true`, the task is skipped |

**Container Environment Structure:**
```yaml
container_environment:
  - key: "ENV_VAR_NAME"
    value: "env_var_value"
  - key: "ANOTHER_VAR"
    value: "another_value"
```

## Prerequisites

- **NGC API Key**: Required for NVCF API access
- **NGC Organization**: Required for function creation
- **Global Environment**: Should be set to `nvcf` or task can be used independently

## Examples

### Basic NVCF Deployment

```yaml
global:
  environment: nvcf
  proxy:
    enabled: true
    port: 8080

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"

tasks:
  create-nvcf-function:
    streaming_function_name: "dante-lls"
    streaming_container_image: "nvcr.io/kit-nvcf:latest"
    streaming_server_port: 49100
    control_server_port: 8011
    container_environment:
      - key: "MODEL_PATH"
        value: "/models/llama2"
      - key: "MAX_TOKENS"
        value: "2048"
```

### Using Pre-Deployed Function

If you already have a deployed function and want to reuse it:

```yaml
ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"

tasks:
  create-nvcf-function:
    streaming_function_name: "existing-function"
    streaming_container_image: "nvcr.io/kit-nvcf:latest"
    function_id: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
    version_id: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
```

### With Proxy Server

Enable a local proxy server for easier testing:

```yaml
global:
  proxy:
    enabled: true
    port: 8080

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"

tasks:
  create-nvcf-function:
    streaming_function_name: "my-streaming-function"
    streaming_container_image: "nvcr.io/my-org/my-image:latest"
    container_environment:
      - key: "LOG_LEVEL"
        value: "debug"
```

## Output

The `create-nvcf-function` task returns a `Result` object containing deployment information that can be used by subsequent tasks:

| Field | Type | Description |
|-------|------|-------------|
| `nvcf_function_id` | string | The created or reused function ID |
| `nvcf_version_id` | string | The created or reused version ID |
| `proxy_address` | string | Proxy server address (if proxy is enabled) |
| `proxy_port` | integer | Proxy server port (if proxy is enabled) |

## Behavior

1. **Function Creation**: If `function_id` is not provided, the task creates a new NVCF streaming function
2. **Function Reuse**: If `function_id` and `version_id` are provided, the task skips creation and uses the existing function
3. **Proxy Server**: If `global.proxy.enabled` is true, starts a local proxy server for the function
4. **Link Generation**: Provides a direct link to the NVCF UI for monitoring the function deployment

## Related Tasks

- `setup-infra` - Legacy task that includes NVCF deployment (deprecated for NVCF use cases)
- `deploy-nvcf-function` - Application deployment that can use NVCF functions
- `validate-application` - Validation of deployed applications including NVCF

## Migration from setup-infra

If you are currently using `setup-infra` with NVCF configuration, migrate to this task:

**Before:**
```yaml
tasks:
  setup-infra:
    nvcf:
      streaming_function_name: "my-function"
      streaming_container_image: "nvcr.io/my-image:latest"
```

**After:**
```yaml
tasks:
  create-nvcf-function:
    streaming_function_name: "my-function"
    streaming_container_image: "nvcr.io/my-image:latest"
```
