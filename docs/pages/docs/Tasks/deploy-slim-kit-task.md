# Deploy Slim Kit Task

## Overview

The `deploy-slim-kit-task` task deploys slim Kit workloads into an existing Kubernetes cluster using a local Helm chart. The task stages the chart into the workspace, writes resolved Helm values, renders the final chart output for inspection, then runs `helm install` or `helm upgrade`.

After deployment, the task also queries Kubernetes for pods and services, logs the raw `kubectl get` output, extracts the `kit-nodeport-*` media and signaling NodePorts, and prints the browser launch URL. When Envoy TLS is enabled, the task generates a self-signed certificate, stores it in a Kubernetes Secret, and mounts that Secret into the Envoy container at runtime.

## Configuration

The `deploy-slim-kit-task` task configuration is defined under the `tasks.deploy-slim-kit-task` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-slim-kit-task:
    skip: false
    namespace: "omniverse"
    image: "nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1"
    helm_release_name: "slim-kit"
    replicas: 1
    start_index: 1
    work_dir: "./slim-kit-helm-chart"
    enable_clusterip_service: true
    enable_nodeport_service: true
    gpu_resource_name: "nvidia.com/gpu"
    gpu_resource_quantity: "1"
    kit_memory: "24Gi"
    node_selector: {}
    enable_envoy_tls: false
    domain_names:
      - "stream.omniverse.com"
    ip_addresses:
      - "10.0.0.15"
```

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `namespace` | string | `"omni-streaming"` | No | Namespace where resources are installed |
| `image` | string | `""` | Yes | Kit application image for the workload |
| `helm_release_name` | string | `"slim-kit"` | No | Helm release name used for install/upgrade |
| `replicas` | integer | `1` | No | Number of slim Kit instances to create |
| `start_index` | integer | `0` | No | Starting index for generated object names |
| `work_dir` | string | `"slim-kit-helm-chart"` | No | Workspace directory for copied chart, values, and rendered output |
| `enable_clusterip_service` | boolean | `true` | No | Whether to render the ClusterIP service |
| `enable_nodeport_service` | boolean | `true` | No | Whether to render the NodePort service |
| `gpu_resource_name` | string | `nvidia.com/gpu` | No | Kubernetes GPU resource name to request. For mixed MIG, use the exact allocatable resource reported by the node, such as `nvidia.com/mig-1g.24gb`. |
| `gpu_resource_quantity` | string | `1` | No | Quantity for `gpu_resource_name` in both requests and limits |
| `kit_memory` | string | `24Gi` | No | Memory request and limit for the Kit application container |
| `node_selector` | map | `{}` | No | Optional pod `nodeSelector`. Dante auto-populates a MIG selector from `deploy-k8s` results when MIG is enabled and this field is unset. |
| `enable_envoy_tls` | boolean | `false` | No | Whether to generate a self-signed Envoy TLS certificate, store it in a Kubernetes Secret, and mount it into Envoy |
| `domain_names` | list of strings | `[]` | No | DNS names included in the self-signed certificate when TLS is enabled |
| `ip_addresses` | list of strings | `[]` | No | IP SAN entries included in the self-signed certificate when TLS is enabled |

## Examples

### Basic Deployment

```yaml
global:
  environment: "noop"
  exec_mode: "standard"
  visualizer:
    enabled: true
    host: "127.0.0.1"
    port: 8888
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: 8080
    show_controls: true

tasks:
  deploy-slim-kit-task:
    namespace: "omniverse"
    image: "nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1"
    helm_release_name: "slim-kit"
    replicas: 1
    start_index: 1
    work_dir: "./slim-kit-helm-chart"

k8s:
  kubeconfig_path: "~/.kube/config"

workflow:
  - deploy-slim-kit-task
```

### Deployment With Envoy TLS

```yaml
tasks:
  deploy-slim-kit-task:
    namespace: "omniverse"
    image: "nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1"
    helm_release_name: "slim-kit"
    replicas: 1
    start_index: 1
    work_dir: "./slim-kit-helm-chart"
    enable_envoy_tls: true
    domain_names:
      - "stream.omniverse.com"
      - "*.omniverse.com"
    ip_addresses:
      - "10.0.0.15"
```

### Disable Optional Services

```yaml
tasks:
  deploy-slim-kit-task:
    image: "nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1"
    enable_clusterip_service: false
    enable_nodeport_service: true
```

### Mixed MIG Deployment

When `deploy-gpu-operator` uses mixed MIG strategy, the device plugin advertises slices as `nvidia.com/mig-*` extended resources. Request those names exactly as shown by node allocatable output. Do not include `+gfx` in the Kubernetes resource name; `+gfx` is part of the configured profile and indicates graphics support, but the schedulable resource is still named like `nvidia.com/mig-1g.24gb`.

This example matches a mixed pool named `mixed-mig` with two `1g.24gb+gfx` slices and one `2g.48gb+gfx` slice. The image field is omitted here.

```yaml
tasks:
  deploy-slim-kit-task:
    gpu_resource_name: "nvidia.com/mig-1g.24gb"
    gpu_resource_quantity: "1"
    kit_memory: "24Gi"
    node_selector:
      workload-type: mig
      node-group: mixed-mig
```

You can verify the rendered pod request with:

```bash
kubectl get pods -n omni-streaming -o json | jq -r '
["Name", "Request"],
(
  .items[]
  | select(.metadata.name | test("^kit-"))
  | . as $pod
  | $pod.spec.containers[]
  | select((.resources.requests // {}) | keys[]? | startswith("nvidia.com/"))
  | [
      $pod.metadata.name,
      ((.resources.requests // {}) | to_entries[] | select(.key | startswith("nvidia.com/")) | "\(.key)=\(.value)")
    ]
)
| @tsv' | column -t
```

### EKS Stream Access

The built-in NodePort service is useful when the node private IPs are reachable from the client. On EKS, a browser outside the VPC may complete signaling but fail media with a STUN timeout if the URL points media at a private node IP and NodePort.

For public access, expose the slim Kit pod with an internet-facing LoadBalancer using the no-TLS port layout:

- TCP `80` -> Envoy signaling target port `49200`
- UDP `443` -> Kit media target port `47998`
- TCP `8080` -> Envoy health target port `8080`

Then use the LoadBalancer hostname for both `signalingserver` and `mediaserver`, with `signalingport=80` and `mediaport=443`. Serving plain signaling on port `443` can make the web client try `wss://`; use TCP port `80` unless Envoy TLS is enabled.

## Workspace Output

The task writes the following artifacts into `work_dir`:

- `chart/` - a full copy of the Helm chart used for deployment
- `chart/values.yaml` - resolved runtime values written into the copied chart
- `values.yaml` - resolved Helm values at the workspace root
- `helm-rendered.yaml` - output of `helm template`

When `work_dir: "./slim-kit-helm-chart"` is used, these artifacts appear under `./slim-kit-helm-chart`.

## How It Works

1. Copies the slim Kit Helm chart into the workspace
2. Resolves runtime values, including optional self-signed TLS material
3. Writes `values.yaml` and `chart/values.yaml`
4. Renders the chart with `helm template` into `helm-rendered.yaml`
5. Creates a Secret containing `tls.crt` and `tls.key` and mounts it into Envoy when TLS is enabled
6. Runs `helm install` or `helm upgrade`
7. Queries `kubectl get pods` and `kubectl get services`
8. Logs runtime pod and service details and prints the generated browser URL

## Run

From `src/dante`:

```bash
export DANTE_GLOBAL_BLOCKONEXIT=never
cd src/dante
go run . execute --workspace /tmp/slim_kit_workspace --task deploy-slim-kit-task
```

The example workspace path uses underscores, but the Dante task name passed to `--task` uses hyphens.

Run the same task in Docker:

```bash
docker run -d --rm \
  --name dante-local-run \
  --network=host \
  -v /tmp/slim_kit_workspace:/tmp/slim_kit_workspace \
  -v "$HOME/.kube/config:/root/.kube/config:ro" \
  dante-local-run \
  execute --workspace /tmp/slim_kit_workspace --task deploy-slim-kit-task
```

## Verify

```bash
helm list -n omniverse
kubectl -n omniverse get deploy,svc,configmap | grep kit
kubectl -n omniverse get pods
```

## Related Tasks

- `destroy-slim-kit-task` - Uninstalls the slim Kit Helm release
- `get-kube-config` - Obtains kubeconfig for an existing cluster
