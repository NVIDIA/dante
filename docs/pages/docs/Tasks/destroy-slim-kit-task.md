# Destroy Slim Kit Task

## Overview

The `destroy-slim-kit-task` task uninstalls a previously deployed slim Kit Helm release from an existing Kubernetes cluster. The task stages the bundled Helm chart into the workspace, writes resolved values for inspection, renders the chart output, then runs `helm uninstall`.

It does not delete the namespace or any resources outside the Helm release. Missing releases are handled gracefully by the shared Helm client.

## Configuration

The `destroy-slim-kit-task` task configuration is defined under the `tasks.destroy-slim-kit-task` section of your `dante.yaml` file.

```yaml
tasks:
  destroy-slim-kit-task:
    skip: false
    namespace: "omniverse"
    helm_release_name: "slim-kit"
    replicas: 2
    start_index: 1
    work_dir: "./slim-kit-helm-chart"
```

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `namespace` | string | `"omni-streaming"` | No | Namespace where the Helm release is installed |
| `helm_release_name` | string | `"slim-kit"` | No | Helm release name to uninstall |
| `replicas` | integer | `1` | No | Number of slim Kit instances originally deployed |
| `start_index` | integer | `0` | No | Starting index originally used during deploy |
| `work_dir` | string | `"slim-kit-helm-chart"` | No | Workspace directory for copied chart, values, and rendered output |

## Examples

### Basic Destruction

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
  destroy-slim-kit-task:
    namespace: "omniverse"
    helm_release_name: "slim-kit"
    replicas: 2
    start_index: 1
    work_dir: "./slim-kit-helm-chart"

k8s:
  kubeconfig_path: "~/.kube/config"

workflow:
  - destroy-slim-kit-task
```

## Workspace Output

The task writes the following artifacts into `work_dir`:

- `chart/` - a full copy of the Helm chart used for uninstall staging
- `chart/values.yaml` - resolved runtime values written into the copied chart
- `values.yaml` - resolved Helm values at the workspace root
- `helm-rendered.yaml` - output of `helm template`

When `work_dir: "./slim-kit-helm-chart"` is used, these artifacts appear under `./slim-kit-helm-chart`.

## How It Works

1. Copies the slim Kit Helm chart into the workspace
2. Writes the resolved Helm values used for staging
3. Renders the chart with `helm template` into `helm-rendered.yaml`
4. Queries `kubectl get pods` and `kubectl get services` before uninstall
5. Runs `helm uninstall`
6. Queries `kubectl get pods` and `kubectl get services` after uninstall

## Run

From `src/dante`:

```bash
export DANTE_GLOBAL_BLOCKONEXIT=never
cd src/dante
go run . execute --workspace /tmp/slim_kit_workspace --task destroy-slim-kit-task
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
  execute --workspace /tmp/slim_kit_workspace --task destroy-slim-kit-task
```

## Verify

```bash
helm list -n omniverse
kubectl -n omniverse get deploy,svc,configmap | grep kit
kubectl -n omniverse get pods
```

## Related Tasks

- `deploy-slim-kit-task` - Installs the slim Kit Helm release
- `get-kube-config` - Obtains kubeconfig for an existing cluster
