# Setup Infrastructure Task

## Overview

The `setup-infra` task is responsible for deploying and configuring infrastructure components across various environments. This task supports MicroK8s and generic Kubernetes cluster setup.

> **⚠️ DEPRECATION NOTICE**
> 
> Several functionalities in this task have been **deprecated** and moved to dedicated tasks:
> - For NVCF deployments, use the [`create-nvcf-function`](create-nvcf-function.md) task
> - For BYOC deployments, use the [`deploy-nvcf-byoc`](deploy-nvcf-byoc.md) task
> 
> See the [Migration Guide](#migration-guide) section below for detailed migration instructions.

## Supported Environments

The `setup-infra` task behavior is determined by the `global.environment` setting:

| Environment | Description | Status |
|-------------|-------------|--------|
| `noop` or empty | No infrastructure deployment | Active |
| `microk8s` | MicroK8s cluster setup with GPU and networking addons | Active |
| `generic-k8s` | Generic Kubernetes cluster with GPU operator, MetalLB, and Nginx ingress | Active |
| `nvcf` | NVIDIA Cloud Functions deployment | **Deprecated** - Use `create-nvcf-function` |
| `nvcf-byoc` | Bring Your Own Cluster for NVCF | **Deprecated** - Use `deploy-nvcf-byoc` |

## Configuration

The `setup-infra` task configuration is defined under the `tasks.setup-infra` section of your `dante.yaml` file.

```yaml
tasks:
  setup-infra:
    skip: false                   # Optional: Skip this task entirely
    nvcf:                         # NVCF-specific configuration (deprecated)
      streaming_function_name: string
      streaming_server_port: 49100
      control_server_port: 8011
      streaming_container_image: string
      container_environment:
      - key: ENV_VAR_NAME
        value: "env_var_value"
      function_id: string
      version_id: string
    byoc:                         # BYOC-specific configuration (deprecated)
      cluster_id: string
      cluster_service_key: string
      region: us-west-1
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |

### NVCF Configuration (Deprecated)

The NVCF configuration is used when deploying NVIDIA Cloud Functions streaming infrastructure.

> **Note**: This configuration is deprecated. Use the [`create-nvcf-function`](create-nvcf-function.md) task instead.

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `streaming_function_name` | string | - | Yes | Name of the NVCF streaming function to create |
| `streaming_server_port` | integer | `49100` | No | Port for the streaming server |
| `control_server_port` | integer | `8011` | No | Port for the control server |
| `streaming_container_image` | string | - | Yes | Container image for the streaming function |
| `container_environment` | list | `[]` | No | List of environment variables for the container |
| `function_id` | string | - | No | Use existing function ID instead of creating new one |
| `version_id` | string | - | No | Use existing version ID instead of creating new one |

**Container Environment Structure:**
```yaml
container_environment:
  - key: "ENV_VAR_NAME"
    value: "env_var_value"
```



### BYOC Configuration (Deprecated)

The BYOC (Bring Your Own Cluster) configuration is used for deploying NVCF components on existing Kubernetes clusters.

> **Note**: This configuration is deprecated. Use the [`deploy-nvcf-byoc`](deploy-nvcf-byoc.md) task instead.

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `cluster_id` | string | - | Yes | The ID of the cluster to use |
| `cluster_service_key` | string | - | Yes | The service key of the cluster to create |
| `region` | string | `us-west-1` | No | AWS region for the cluster |

### MicroK8s Environment

When `global.environment` is set to `microk8s`, the task enables the following MicroK8s addons:

- **nvidia** - NVIDIA GPU support
- **metallb** - Load balancer using the SSH target's IP address
- **ingress** - Nginx ingress controller

**Requirements:**
- SSH client must be configured with access to the MicroK8s host
- MicroK8s must already be installed on the target system

### Generic Kubernetes Environment

When `global.environment` is set to `generic-k8s`, the task ensures core ingress/LB components are present and delegates GPU/NVCA operators to dedicated tasks:

1. **MetalLB**

   - Repository: `https://metallb.github.io/metallb`
   - Namespace: `metallb-system`

2. **Nginx Ingress Controller**

   - Repository: `https://kubernetes.github.io/ingress-nginx`
   - Namespace: `ingress-nginx`
   - Custom values:
     - `controller.service.type: NodePort`
     - `controller.service.nodePorts.http: 32080`
     - `controller.service.nodePorts.https: 32443`

3. Delegated Operator Installs

   - [`deploy-gpu-operator`](deploy-gpu-operator.md)
   - [`deploy-nvca-operator`](deploy-nvca-operator.md)

   Both tasks are invoked by `setup-infra` so they run immediately after cluster prerequisites. You can customize their parameters under `tasks.deploy-gpu-operator` and `tasks.deploy-nvca-operator` in your `dante.yaml`.

**Requirements:**

- Kubernetes cluster must be accessible via configured kubeconfig
- Helm must be available

## Examples

### MicroK8s Setup

```yaml
global:
  environment: microk8s

ssh:
  ip_address: "192.168.1.100"
  port: 22
  user: "ubuntu"
  private_key: "/path/to/private_key"

tasks:
  setup-infra: {}
```

### Generic Kubernetes Setup

```yaml
global:
  environment: generic-k8s

k8s:
  kubeconfig: "/path/to/kubeconfig"

tasks:
  setup-infra: {}
```

### Skip Infrastructure Deployment

```yaml
global:
  environment: noop

tasks:
  setup-infra:
    skip: true
```

### NVCF Deployment (Deprecated)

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
  setup-infra:
    nvcf:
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

> **Warning**: This example uses deprecated functionality. Migrate to `create-nvcf-function` task.

### BYOC Cluster Setup (Deprecated)

```yaml
global:
  environment: nvcf-byoc

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"

tasks:
  setup-infra:
    byoc:
      cluster_id: "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"
      cluster_service_key: "nvapi-0000000000000000000000000000000000000000000000000000000000000000"
      region: "us-west-1"
```

> **Warning**: This example uses deprecated functionality. Migrate to `deploy-nvcf-byoc` task.

## Output

The `setup-infra` task returns a `Result` object containing deployment information:

**NVCF Results** (when using deprecated NVCF configuration)

- `NVCFFunctionID` - The created or referenced function ID
- `NVCFVersionID` - The created or referenced version ID  
- `ProxyAddress` - Proxy server address (if proxy is enabled)
- `ProxyPort` - Proxy server port (if proxy is enabled)

**BYOC Results** (when using deprecated BYOC configuration)

- No specific output values (deploys to existing cluster)

**MicroK8s Results**

- No specific output values (cluster addons are enabled directly)

**Generic K8s Results**

- No specific output values (Helm charts are installed directly)

## Migration Guide

### Migrating from NVCF Configuration

If you are currently using `setup-infra` with NVCF configuration, you should migrate to the dedicated `create-nvcf-function` task. When you run the deprecated configuration, you'll see deprecation warnings in the logs.

**Before (Deprecated):**
```yaml
global:
  environment: nvcf

tasks:
  setup-infra:
    nvcf:
      streaming_function_name: "my-function"
      streaming_container_image: "nvcr.io/my-org/my-image:latest"
      streaming_server_port: 49100
      control_server_port: 8011
      container_environment:
        - key: "MODEL_PATH"
          value: "/models/llama2"
```

**After (Recommended):**
```yaml
global:
  environment: nvcf

tasks:
  create-nvcf-function:
    streaming_function_name: "my-function"
    streaming_container_image: "nvcr.io/my-org/my-image:latest"
    streaming_server_port: 49100
    control_server_port: 8011
    container_environment:
      - key: "MODEL_PATH"
        value: "/models/llama2"
```

See the [`create-nvcf-function` task documentation](create-nvcf-function.md) for complete configuration options.

### Migrating from BYOC Configuration

If you are currently using `setup-infra` with BYOC configuration, you should migrate to the dedicated `deploy-nvcf-byoc` task. When you run the deprecated configuration, you'll see deprecation warnings in the logs.

**Before (Deprecated):**
```yaml
global:
  environment: nvcf-byoc

tasks:
  setup-infra:
    byoc:
      cluster_id: "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"
      cluster_service_key: "nvapi-0000000000000000000000000000000000000000000000000000000000000000"
      region: "us-west-1"
```

**After (Recommended):**
```yaml
global:
  environment: nvcf-byoc

tasks:
  deploy-nvcf-byoc:
    cluster_id: "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE"
    cluster_service_key: "nvapi-0000000000000000000000000000000000000000000000000000000000000000"
    region: "us-west-1"
```

See the [`deploy-nvcf-byoc` task documentation](deploy-nvcf-byoc.md) for complete configuration options.

### Benefits of Migration

Migrating to the dedicated tasks provides several benefits:
- **Clearer Intent**: Task names clearly indicate their purpose
- **Better Modularity**: Easier to compose workflows with single-purpose tasks
- **Improved Maintainability**: Dedicated tasks are easier to update and extend
- **Enhanced Documentation**: Each task has focused, detailed documentation
- **Backward Compatibility**: The deprecated configurations still work but delegate to new tasks internally

## Implementation Details

### Task Workflow

1. **Initialization**: The task validates the environment and configuration
2. **Validation**: Environment-specific validation is performed:
   - NVCF/BYOC: Delegated to respective tasks
3. **Execution**: Based on the environment, the appropriate setup method is called:
   - **noop**: Returns immediately with no action
   - **microk8s**: Enables MicroK8s addons via SSH
   - **generic-k8s**: Installs Helm charts for GPU operator, MetalLB, and ingress
   - **nvcf**: Delegates to `create-nvcf-function` task (with deprecation warning)
   - **nvcf-byoc**: Delegates to `deploy-nvcf-byoc` task (with deprecation warning)

### Error Handling

- If an unsupported environment is specified, the task is automatically skipped with a notice
- Configuration validation failures provide suggestions for fixing the configuration
- Infrastructure deployment errors are propagated with descriptive error messages

## Related Tasks

- [`deploy-k8s`](deploy-k8s.md) - Kubernetes cluster deployment on cloud providers
- [`deploy-nvcf-function`](deploy-nvcf-function.md) - Application deployment to Kubernetes
- [`validate-system`](validate-system.md) - System validation and health checks
- [`remove-infra`](remove-infra.md) - Infrastructure cleanup and teardown
- [`create-nvcf-function`](create-nvcf-function.md) - NVCF streaming function deployment (recommended for NVCF)
- [`deploy-nvcf-byoc`](deploy-nvcf-byoc.md) - NVCF BYOC infrastructure deployment (recommended for BYOC)

## Required Clients

Depending on the environment, the following clients must be configured:

| Environment | Required Clients |
|-------------|------------------|
| `microk8s` | `ssh` |
| `generic-k8s` | `k8s` (kubeconfig) |
| `nvcf` | `ngc` |
| `nvcf-byoc` | `ngc`, `k8s` |

See the Client documentation for details on configuring each client.
