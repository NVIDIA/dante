# Validate System Task

## Overview

The `validate-system` task is responsible for validating the system configuration and hardware capabilities of the target environment. This task checks GPU drivers, CPU specifications, memory availability, and other system requirements to ensure the environment is suitable for running NVIDIA Omniverse applications.

## Configuration

The `validate-system` task configuration is defined under the `tasks.validate-system` section of your `dante.yaml` file.

```yaml
tasks:
  validate-system:
    skip: false                    # Optional: Skip this task entirely
    expected_driver_version:       # List of allowed driver versions
      - "535.*"
      - "550.*"
      - "570.*"
    strategies:                    # Validation strategies to use
      - "node_labels"
      - "exec"
    exec:                         # Exec strategy configuration
      pod_name: "validation-pod"
      namespace: "default"
    node_labels:                  # Node labels strategy configuration
      # No configuration needed
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |

### Driver Version Validation

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `expected_driver_version` | list | `["535.*", "550.*", "570.*"]` | No | List of regex patterns for allowed NVIDIA driver versions |

### Validation Strategies

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `strategies` | list | `["node_labels"]` | No | List of validation strategies to use. Options: `exec`, `node_labels` |

### Exec Strategy Configuration

The exec strategy runs validation commands inside a Kubernetes pod.

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `pod_name` | string | - | No | Name of the pod to use for validation |
| `namespace` | string | `default` | No | Kubernetes namespace for the validation pod |

### Node Labels Strategy Configuration

The node labels strategy validates system information using Kubernetes node labels:

- Counts nodes labeled `node-type=gpu` and logs the count
- Waits until any node has the label `nvidia.com/cuda.driver-version.full` and logs its value (waits up to 15 minutes)

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| No configuration needed | - | - | - | Uses existing node labels for validation |

## Examples

### Basic System Validation

```yaml
global:
  environment: eks

tasks:
  validate-system:
    expected_driver_version:
      - "535.*"
      - "550.*"
    strategies:
      - "node_labels"
```

### Multi-Strategy Validation

```yaml
global:
  environment: aks

tasks:
  validate-system:
    expected_driver_version:
      - "570.*"
    strategies:
      - "node_labels"
      - "exec"
    exec:
      pod_name: "system-validation"
      namespace: "validation"
```

### Skip System Validation

```yaml
global:
  environment: nvcf

tasks:
  validate-system:
    skip: true
```

## Output

The `validate-system` task returns a `Result` object containing system information:

**System Information**

- `GPUInfo` - GPU driver version, CUDA version, and GPU details
- `CPUInfo` - CPU model, architecture, cores, and frequency
- `MemoryInfo` - Total, used, and free memory

**GPU Information Structure:**
```yaml
GPUInfo:
  DriverVersion: "535.86.10"
  CUDAVersion: "12.2"
  GPUs:
    - Model: "NVIDIA A100-SXM4-40GB"
      VRAM:
        Total: "40960 MiB"
        Used: "0 MiB"
        Free: "40960 MiB"
```

**CPU Information Structure:**
```yaml
CPUInfo:
  Model: "Intel(R) Xeon(R) Platinum 8375C"
  Architecture: "x86_64"
  Virtualization: "VMX"
  NumCores: "32"
  MaxFrequencyMHz: "3500"
  MinFrequencyMHz: "1200"
```

**Memory Information Structure:**
```yaml
MemoryInfo:
  Total: "128 GiB"
  Used: "2.1 GiB"
  Free: "125.9 GiB"
```

## Error Handling and Logging

During execution, the task provides detailed logging about its retry behavior:

### Retry Attempts
- **Warning logs** when strategies fail: `"checkExec failed, will retry"` or `"checkNodeLabels failed, will retry"`
- **Info logs** when retrying: `"Retrying validation in 15 seconds..."` with `remaining_time` field showing total time left
- **Success log** when all strategies complete: `"All validation completed successfully"`

### Timeout Scenarios
- **Error log** when timeout is reached: `"Validation timeout reached after 5 minutes"`
- **Task failure** with descriptive error message: `"validation timeout: failed after 5 minutes of retries"`

### Common Failure Scenarios
- **Network connectivity issues** - Temporary network problems will trigger retries
- **Resource unavailability** - If system resources are temporarily unavailable, retries may succeed
- **Kubernetes API delays** - Slow API responses may cause initial failures but succeed on retry

**Tip**: Monitor the logs to understand why validation is failing and whether it's a temporary issue that will resolve with retries.

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service  
- **MicroK8s** - MicroK8s local cluster
- **Generic K8s** - Generic Kubernetes cluster

**Note:** This task is not implemented for NVCF environments as there is no direct access to the host system.

## Related Tasks

- `deploy-infra` - Infrastructure deployment
- `deploy-nvcf-function` - Application deployment
- `validate-application` - Application validation
- `quota-check` - Resource quota validation 