# Launch Kube Port Forward Task

## Overview

The `launch-kube-port-forward` task establishes multiple Kubernetes port-forward connections, allowing local access to services running in a Kubernetes cluster. This task launches a supervisor goroutine for each `kubectl port-forward` command and tracks the active local ports for each named forward.

The port-forward connections remain active for the duration of the Dante process and are automatically cleaned up when the process exits. If a `kubectl port-forward` process exits unexpectedly, Dante restarts it in the background with bounded exponential backoff.

## Configuration

The `launch-kube-port-forward` task configuration is defined under the `tasks.launch-kube-port-forward` section of your `dante.yaml` file.

```yaml
tasks:
  launch-kube-port-forward:
    skip: false
    port_forwards:
      nvcf-api:
        service: "service/nvcf-api"
        namespace: "nvcf"
        local_port: 8080
        service_port: 8080
      cassandra:
        service: "service/cassandra"
        namespace: "cassandra-system"
        local_port: 9042
        service_port: 9042
```

### Configuration Parameters

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `skip` | bool | `false` | If true, skip launching port forwards |
| `port_forwards` | map[string]PortForward | | Map of port forward names to their configurations |

### PortForward Configuration

Each entry in the `port_forwards` map has the following structure:

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `service` | string | | Kubernetes resource to forward (e.g., `"service/my-service"`, `"pod/my-pod"`) |
| `namespace` | string | `"default"` | Kubernetes namespace where the resource is located |
| `local_port` | uint16 | | Local port to forward from |
| `service_port` | uint16 | | Remote port on the service/pod to forward to |

## Results

The task outputs the following results to `WorkflowResults.LaunchKubePortForward`:

| Field | Type | Description |
|-------|------|-------------|
| `active_forwards` | map[string]uint16 | Map of port forward names to their active local ports |

## Usage Examples

### Forward Single Service

Forward a single service to localhost:

```yaml
tasks:
  launch-kube-port-forward:
    port_forwards:
      nvcf-api:
        service: "service/nvcf-api"
        namespace: "nvcf"
        local_port: 8080
        service_port: 8080
```

After this task runs, you can access the NVCF API at `http://localhost:8080`.

### Forward Multiple Services

Forward multiple services concurrently:

```yaml
tasks:
  launch-kube-port-forward:
    port_forwards:
      nvcf-api:
        service: "service/nvcf-api"
        namespace: "nvcf"
        local_port: 8080
        service_port: 8080
      cassandra:
        service: "service/cassandra"
        namespace: "cassandra-system"
        local_port: 9042
        service_port: 9042
      nats:
        service: "service/nats"
        namespace: "nats-system"
        local_port: 4222
        service_port: 4222
```

### Forward to Pod

Forward directly to a pod instead of a service:

```yaml
tasks:
  launch-kube-port-forward:
    port_forwards:
      my-debug-pod:
        service: "pod/my-debug-pod"
        namespace: "default"
        local_port: 9090
        service_port: 9090
```

### Use Different Local Port

Forward a service to a different local port:

```yaml
tasks:
  launch-kube-port-forward:
    port_forwards:
      nvcf-api-alt:
        service: "service/nvcf-api"
        namespace: "nvcf"
        local_port: 18080  # Different from service port
        service_port: 8080
```

## Running the Task

To run the task using the Dante CLI:

```bash
./src/dante/dante execute -w launch-kube-port-forward --workspace /path/to/workspace
```

Or as part of a workflow:

```yaml
workflow:
  - deploy-k8s
  - deploy-nvcf-control-plane
  - launch-kube-port-forward
  - create-nvcf-function  # Can now access services via localhost
```

## Behavior

The `launch-kube-port-forward` task:

1. Starts each configured port-forward command and its supervisor goroutine
2. Waits for each port-forward to be established (up to 30 seconds per forward)
3. Returns immediately once all forwards are established
4. Supervises each `kubectl` process and restarts unexpected exits with a backoff from 1 to 30 seconds
5. Maintains the port-forwards for the lifetime of the Dante process
6. Automatically cleans up all port-forwards when the Dante process exits

The port-forward connections are **non-blocking** - the task returns as soon as all forwards are established, and the connections remain active in the background.

## Dependencies

This task requires:

- A running Kubernetes cluster with kubeconfig access
- `kubectl` binary available in PATH
- The target services/pods must exist in the specified namespaces

## Accessing Results in Subsequent Tasks

You can access the active port mappings in subsequent tasks:

```go
if r.LaunchKubePortForward != nil {
    nvcfPort := r.LaunchKubePortForward.ActiveForwards["nvcf-api"]
    apiURL := fmt.Sprintf("http://localhost:%d", nvcfPort)
    // Use the apiURL to interact with the service
}
```

## Notes

- Port-forwards are managed by the `kubectl` package's `PortForward` method
- The task will fail if any port-forward cannot be established within the timeout period (30 seconds)
- Local ports must be available on the host system
- Port conflicts will cause the task to fail
- All port-forwards share the same kubeconfig and cluster context
- The stdout and stderr of `kubectl port-forward` commands are output to the console for debugging
- Restart delays increase after repeated failures and reset after a forward remains stable for 30 seconds

## Troubleshooting

### "Failed to start port forward"

Check that:

- The target service/pod exists in the specified namespace
- The namespace name is correct
- You have permissions to access the resource

### "Port forward timed out after 30 seconds"

This can happen if:

- The service is not ready or not responding
- Network connectivity issues between kubectl and the API server
- The target port on the service/pod is not listening

### "Unable to listen on port"

Check that:

- The local port is not already in use by another process
- You have permissions to bind to the local port
- The port number is valid (1-65535)

### Port forward disconnects unexpectedly

Dante automatically restarts an unexpectedly disconnected `kubectl` process. Check the task log for restart failures if the local port does not recover. Port-forwards remain tied to the Dante process lifecycle, so all forwards terminate when Dante exits.

## Example Workflow

Here's a complete example workflow that deploys NVCF control plane and establishes port-forwards for local development:

```yaml
tasks:
  deploy-k8s:
    # ... k8s config ...
  
  deploy-nvcf-control-plane:
    # ... control plane config ...
  
  launch-kube-port-forward:
    port_forwards:
      nvcf-api:
        service: "service/nvcf-api"
        namespace: "nvcf"
        local_port: 8080
        service_port: 8080
      api-keys:
        service: "service/api-keys"
        namespace: "api-keys"
        local_port: 8081
        service_port: 8080

workflow:
  - deploy-k8s
  - deploy-nvcf-control-plane
  - launch-kube-port-forward
```

After running this workflow, you can interact with the NVCF API at `http://localhost:8080` and the API Keys service at `http://localhost:8081`.
