# Get Kube Logs Task

## Overview

The `get-kube-logs` task is responsible for collecting and retrieving Kubernetes diagnostics across various namespaces. It always collects container logs, namespace events, and pod specs. This task supports collecting data from default OVAS pods as well as custom pod selections.

## Configuration

The `get-kube-logs` task configuration is defined under the `tasks.get-kube-logs` section of your `dante.yaml` file.

```yaml
tasks:
  get-kube-logs:
    skip: false                    # Optional: Skip this task entirely
    disable_default_selections: false  # Disable default OVAS pod selections
    output_directory: "kube_logs"   # Directory to save logs and Kubernetes assets
    parallelism: 8                 # Maximum concurrent pod or namespace collections
    namespaces:                    # Custom namespace collections
      - namespace: "omni-streaming"
        pod_selectors:
          - label_selector: "app=streaming"
            container_names: ["streaming", "manager"]
          - name_pattern: "streaming-*"
            container_names: ["streaming"]
      - namespace: "default"
        pod_selectors:
          - label_selector: "app=applications"
            container_names: ["applications"]
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `disable_default_selections` | boolean | `false` | No | Disable default OVAS pod selections |
| `output_directory` | string | `"kube_logs"` | No | Directory to save collected logs and Kubernetes assets |
| `parallelism` | integer | `8` | No | Maximum number of pod log collections or namespace event collections to run concurrently. Set to `1` for serial collection |

### Namespace Collections

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `namespace` | string | - | Yes | Kubernetes namespace to collect logs from (empty for all namespaces) |
| `pod_selectors` | list | - | Yes | List of pod selectors for the namespace |

### Pod Selector Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `label_selector` | string | - | No | Kubernetes label selector for pod filtering |
| `name_pattern` | string | - | No | Pattern to match pod names |
| `container_names` | list | - | No | List of container names to collect logs from |

## Examples

### Basic Log Collection

```yaml
global:
  environment: eks

tasks:
  get-kube-logs:
    output_directory: "kube_logs"
    parallelism: 8
    namespaces:
      - namespace: "omni-streaming"
        pod_selectors:
          - label_selector: "app=streaming"
            container_names: ["streaming"]
```

### Custom Pod Selection

```yaml
global:
  environment: aks

tasks:
  get-kube-logs:
    disable_default_selections: true
    output_directory: "custom_kube_logs"
    namespaces:
      - namespace: "omni-streaming"
        pod_selectors:
          - name_pattern: "streaming-*"
            container_names: ["streaming", "manager"]
      - namespace: "default"
        pod_selectors:
          - label_selector: "app=applications"
            container_names: ["applications", "web"]
```

### All Namespaces Log Collection

```yaml
global:
  environment: eks

tasks:
  get-kube-logs:
    output_directory: "all_kube_logs"
    namespaces:
      - namespace: ""  # Empty string for all namespaces
        pod_selectors:
          - label_selector: "app"
            container_names: ["main"]
```

### Skip Log Collection

```yaml
global:
  environment: noop

tasks:
  get-kube-logs:
    skip: true
```

## Output

The `get-kube-logs` task returns a `Result` object with the output directories used for collected assets.

| Field | Description |
|-------|-------------|
| `OutputDirectory` | Root output directory configured by `output_directory` |
| `LogsDirectory` | Directory containing collected container logs |
| `EventsDirectory` | Directory containing collected namespace events |
| `PodSpecsDirectory` | Directory containing collected pod specs |

Assets are written to the output directory using this structure:

- `<output_directory>/events/<namespace>/events.yaml`
- `<output_directory>/pod_specs/<namespace>/<pod>.yaml`
- `<output_directory>/logs/<namespace>/<pod>/<container>.log`

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service
- **MicroK8s** - MicroK8s local cluster
- **Generic K8s** - Generic Kubernetes cluster

## Related Tasks

- `deploy-nvcf-function` - Application deployment
- `validate-application` - Application validation
- `validate-system` - System validation
- `get-kube-config` - Retrieve cluster configuration
