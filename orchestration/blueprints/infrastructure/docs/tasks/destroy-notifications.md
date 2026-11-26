# Destroy Notifications Task

## Overview

The `destroy-notifications` task removes the notification services stack deployed by `deploy-notifications`. This includes uninstalling RabbitMQ, event-aggregation-service, and event-consumer-service Helm releases, and optionally deleting associated secrets.

## Configuration

The `destroy-notifications` task configuration is defined under the `tasks.destroy-notifications` section of your `dante.yaml` file.

```yaml
tasks:
  destroy-notifications:
    skip: false                       # Optional: Skip destruction (default: false)
    namespace: "storage-api"          # Optional: Namespace where services are deployed
    rabbitmq_release_name: "rabbitmq" # Optional: RabbitMQ Helm release name
    event_aggregation_release_name: "storage-api-event-aggregation-service"
    event_consumer_release_name: "storage-api-event-consumer-service"
    delete_secrets: true              # Optional: Delete notification secrets
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When `true`, the task is skipped |
| `namespace` | string | `"storage-api"` | No | Namespace where notification services are deployed |
| `rabbitmq_release_name` | string | `"rabbitmq"` | No | Helm release name for RabbitMQ |
| `event_aggregation_release_name` | string | `"storage-api-event-aggregation-service"` | No | Helm release name for event-aggregation-service |
| `event_consumer_release_name` | string | `"storage-api-event-consumer-service"` | No | Helm release name for event-consumer-service |
| `delete_secrets` | boolean | `true` | No | Delete notification-related secrets (`event-aggregation-env`, `event-consumer-env`) |

**Important:** The release names must match what was used during deployment. If you customized release names in `deploy-notifications`, use the same names here.

## How It Works

The `destroy-notifications` task performs cleanup in reverse order of deployment:

1. **Uninstall event-consumer-service**: Removes the event consumer Helm release
2. **Uninstall event-aggregation-service**: Removes the event aggregation Helm release
3. **Delete secrets** (if `delete_secrets: true`): Removes `event-aggregation-env` and `event-consumer-env` secrets
4. **Uninstall RabbitMQ**: Removes the RabbitMQ Helm release (last, since services depend on it)

The task continues even if individual uninstall operations fail (e.g., if a release doesn't exist), logging warnings for any failures.

## Prerequisites

- **Kubernetes Cluster Access**: Valid kubeconfig with access to the target cluster
- **Helm**: Helm client available (used internally by Dante)

## Examples

### Basic Destruction

```yaml
global:
  environment: eks

tasks:
  destroy-notifications:
    skip: false
```

### Skip Secret Deletion

```yaml
tasks:
  destroy-notifications:
    skip: false
    delete_secrets: false  # Keep secrets for debugging
```

### Custom Release Names

If you used custom release names during deployment:

```yaml
tasks:
  destroy-notifications:
    skip: false
    rabbitmq_release_name: "my-rabbitmq"
    event_aggregation_release_name: "my-event-aggregation"
    event_consumer_release_name: "my-event-consumer"
```

### Different Namespace

```yaml
tasks:
  destroy-notifications:
    skip: false
    namespace: "custom-namespace"
```

## Output

The task returns an empty `Result` object. The destruction is considered successful if it completes without fatal errors (individual component failures are logged as warnings).

## Related Tasks

- **`deploy-notifications`**: Deploy notification services (creates what this task destroys)
- **`destroy-k8s`**: Destroy the entire Kubernetes cluster (includes all workloads)

## Troubleshooting

### Common Issues

1. **Release Not Found**: This is normal if services were already removed or never deployed. The task logs a warning and continues.

2. **Namespace Not Found**: If the namespace doesn't exist, Helm uninstall will fail gracefully.

3. **Stuck Pods**: If pods are stuck terminating, you may need to manually delete them:
   ```bash
   kubectl delete pods -n storage-api -l app.kubernetes.io/name=rabbitmq --force --grace-period=0
   ```

### Verification Commands

```bash
# Check remaining Helm releases
helm list -n storage-api

# Check remaining pods
kubectl get pods -n storage-api

# Check remaining secrets
kubectl get secrets -n storage-api | grep -E "event-aggregation|event-consumer"
```

### Manual Cleanup

If automated destruction fails, you can manually clean up using the default release names:

```bash
# Uninstall Helm releases (use your custom names if you changed them during deployment)
helm uninstall storage-api-event-consumer-service -n storage-api
helm uninstall storage-api-event-aggregation-service -n storage-api
helm uninstall rabbitmq -n storage-api

# Delete secrets
kubectl delete secret event-aggregation-env event-consumer-env -n storage-api
```

## Usage in Workflows

```yaml
workflows:
  deploy:
    - name: deploy-k8s
    - name: deploy-notifications
    - name: deploy-storage-api-storage
    - name: deploy-storage-api-discovery
  destroy:
    - name: destroy-notifications
    - name: destroy-k8s
```

**Note:** In the destroy workflow, `destroy-notifications` should run before `destroy-k8s` to cleanly remove Kubernetes resources before the cluster is destroyed. However, if running `destroy-k8s` alone, it will destroy all resources with the cluster anyway.
