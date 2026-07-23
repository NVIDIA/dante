# Deploy Notifications Task

## Overview

The `deploy-notifications` task deploys the notification services stack required for real-time storage event notifications. This includes RabbitMQ as the message broker and two event services (event-aggregation-service and event-consumer-service) that work together to process and deliver storage events to clients.

**Note:** This task is **disabled by default**. You must explicitly set `enabled: true` to deploy notification services.

## Configuration

The `deploy-notifications` task configuration is defined under the `tasks.deploy-notifications` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-notifications:
    enabled: true                    # Required: Set to true to deploy (default: not enabled)
    namespace: "storage-api"         # Optional: Kubernetes namespace
    ngc_repo_token: "your-token"     # Optional: NGC API token (uses ngc.api_key if not set)
    repo: "https://helm.ngc.nvidia.com/your-ngc-org/your-repository"
    registry_secret:
      enabled: true
      name: "regcred"
      server: "nvcr.io"
    rabbitmq:
      chart: "ngc/rabbitmq"
      chart_version: "99.3.0"
      image_tag: "4.1.3-debian-12-r1"
      image_repository_prefix: "your-ngc-org/your-repository"
      username: "admin"
      password: "${RABBITMQ_PASSWORD}"
      erlang_cookie: "${RABBITMQ_ERLANG_COOKIE}"
    event_aggregation:
      chart: "ngc/event-aggregation-service"
      chart_version: ""              # Empty = latest; set to pin a specific version
      grpc_port: 50051
      rest_port: 8000
    event_consumer:
      chart: "ngc/event-consumer-service"
      chart_version: ""              # Empty = latest; set to pin a specific version
      grpc_port: 50051
      rest_port: 8000
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `enabled` | boolean | `false` | No | Set to `true` to deploy notification services (opt-in) |
| `namespace` | string | `"storage-api"` | No | Kubernetes namespace to deploy into |
| `work_dir` | string | `"notifications-workspace"` | No | Scratch directory for helm charts and values |
| `repo` | string | `""` | Yes | Helm repository URL for charts |
| `ngc_repo_token` | string | - | No | NGC API token for Helm repo authentication. Uses `ngc.api_key` if not set |

### Registry Secret Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `registry_secret.enabled` | boolean | `true` | No | Enable docker-registry secret creation |
| `registry_secret.name` | string | `"regcred"` | No | Name of the registry secret |
| `registry_secret.server` | string | `"nvcr.io"` | No | Docker registry server |
| `registry_secret.username` | string | `"$oauthtoken"` | No | Registry username |

**Note:** The registry secret password is derived from `ngc_repo_token` (or `ngc.api_key` if not set).

### RabbitMQ Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `rabbitmq.chart` | string | `""` | Yes | User-supplied Helm chart reference |
| `rabbitmq.chart_version` | string | `"99.3.0"` | No | Helm chart version |
| `rabbitmq.image_tag` | string | `"4.1.3-debian-12-r1"` | No | Container image tag |
| `rabbitmq.image_repository_prefix` | string | `""` | Yes | Repository prefix for the RabbitMQ image |
| `rabbitmq.release_name` | string | `"rabbitmq"` | No | Helm release name |
| `rabbitmq.username` | string | `"admin"` | No | RabbitMQ admin username |
| `rabbitmq.password` | string | `""` | Yes | RabbitMQ admin password |
| `rabbitmq.erlang_cookie` | string | `""` | Yes | Erlang cookie for cluster auth |
| `rabbitmq.values` | map | `{}` | No | Additional Helm values to merge |

### Event Aggregation Service Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `event_aggregation.chart` | string | `""` | Yes | User-supplied Helm chart reference |
| `event_aggregation.chart_version` | string | `""` (latest) | No | Chart version to pin (empty = latest) |
| `event_aggregation.release_name` | string | `"storage-api-event-aggregation-service"` | No | Helm release name |
| `event_aggregation.grpc_port` | integer | `50051` | No | gRPC service port |
| `event_aggregation.rest_port` | integer | `8000` | No | REST API service port |
| `event_aggregation.values` | map | `{}` | No | Additional Helm values to merge |

### Event Consumer Service Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `event_consumer.chart` | string | `""` | Yes | User-supplied Helm chart reference |
| `event_consumer.chart_version` | string | `""` (latest) | No | Chart version to pin (empty = latest) |
| `event_consumer.release_name` | string | `"storage-api-event-consumer-service"` | No | Helm release name |
| `event_consumer.grpc_port` | integer | `50051` | No | gRPC service port |
| `event_consumer.rest_port` | integer | `8000` | No | REST API service port |
| `event_consumer.values` | map | `{}` | No | Additional Helm values to merge |

### Telemetry

OpenTelemetry (OTel) telemetry is **enabled by default** for both event services via the `OMNI_EVENTS_TELEMETRY_ENABLED` environment variable. The services use their built-in OTel libraries for instrumentation.

**Note:** CloudWatch and OTel Operator auto-instrumentation are disabled via pod annotations to prevent conflicts with the services' built-in OTel libraries (which can cause protobuf version mismatches and missing propagator errors).

To disable telemetry, override via the `values` configuration:

```yaml
tasks:
  deploy-notifications:
    enabled: true
    event_aggregation:
      values:
        env:
          OMNI_EVENTS_TELEMETRY_ENABLED: "false"
    event_consumer:
      values:
        env:
          OMNI_EVENTS_TELEMETRY_ENABLED: "false"
```

## How It Works

The `deploy-notifications` task performs the following operations:

1. **Namespace Setup**: Creates the target namespace if it doesn't exist
2. **Registry Secret**: Creates a docker-registry secret for pulling images from nvcr.io
3. **RabbitMQ Deployment**: Deploys RabbitMQ as the message broker and waits for it to be ready
4. **Event Service Secrets**: Creates secrets containing the RabbitMQ connection URI for both event services
5. **Event Aggregation Service**: Deploys the aggregation service that collects and aggregates storage events
6. **Event Consumer Service**: Deploys the consumer service that delivers events to subscribed clients

## Prerequisites

- **Kubernetes Cluster**: A running Kubernetes cluster with kubectl access
- **NGC API Key**: Valid NGC API key with access to the configured repository
- **deploy-k8s or existing cluster**: Either run `deploy-k8s` first, or have kubeconfig configured

## Examples

### Basic Notifications Deployment

```yaml
global:
  environment: eks

ngc:
  api_key: "your-ngc-api-key"

tasks:
  deploy-notifications:
    enabled: true  # Required to enable deployment
    repo: "https://helm.ngc.nvidia.com/your-ngc-org/your-repository"
    rabbitmq:
      chart: "ngc/rabbitmq"
      image_repository_prefix: "your-ngc-org/your-repository"
      password: "${RABBITMQ_PASSWORD}"
      erlang_cookie: "${RABBITMQ_ERLANG_COOKIE}"
    event_aggregation:
      chart: "ngc/event-aggregation-service"
    event_consumer:
      chart: "ngc/event-consumer-service"
```

### Full Configuration Example

```yaml
global:
  environment: eks

ngc:
  api_key: "your-ngc-api-key"

tasks:
  deploy-notifications:
    enabled: true
    namespace: "storage-api"
    ngc_repo_token: "your-ngc-api-key"
    repo: "https://helm.ngc.nvidia.com/your-ngc-org/your-repository"
    registry_secret:
      enabled: true
      name: "regcred"
    rabbitmq:
      chart: "ngc/rabbitmq"
      image_repository_prefix: "your-ngc-org/your-repository"
      username: "admin"
      password: "${RABBITMQ_PASSWORD}"
      erlang_cookie: "${RABBITMQ_ERLANG_COOKIE}"
    event_aggregation:
      chart: "ngc/event-aggregation-service"
      chart_version: "1.4.5"         # Pin to a specific version if desired
    event_consumer:
      chart: "ngc/event-consumer-service"
      chart_version: "1.7.5"         # Pin to a specific version if desired
```

### With Custom Helm Values

```yaml
tasks:
  deploy-notifications:
    enabled: true
    rabbitmq:
      values:
        resources:
          limits:
            memory: "2Gi"
            cpu: "1000m"
    event_aggregation:
      values:
        resources:
          limits:
            memory: "512Mi"
```

## Output

The task returns a `Result` object containing service endpoints:

| Field | Type | Description |
|-------|------|-------------|
| `rabbitmq_host` | string | RabbitMQ service hostname |
| `rabbitmq_port` | integer | RabbitMQ service port (5672) |
| `event_aggregation_service_grpc_host` | string | Event aggregation gRPC hostname |
| `event_aggregation_service_grpc_port` | integer | Event aggregation gRPC port |
| `event_aggregation_service_rest_host` | string | Event aggregation REST hostname |
| `event_aggregation_service_rest_port` | integer | Event aggregation REST port |
| `event_consumer_service_grpc_host` | string | Event consumer gRPC hostname |
| `event_consumer_service_grpc_port` | integer | Event consumer gRPC port |
| `event_consumer_service_rest_host` | string | Event consumer REST hostname |
| `event_consumer_service_rest_port` | integer | Event consumer REST port |

## Integration with Storage Service

When notifications are deployed, the `deploy-storage-api-storage` task automatically configures the storage service to:

1. **Poll SQS for events** (if SQS is configured via `deploy-k8s`)
2. **Forward events to event-aggregation-service** via gRPC

This integration requires that `deploy-k8s` creates the SQS queue infrastructure first.

## Related Tasks

- **`destroy-notifications`**: Remove notification services
- **`deploy-storage-api-storage`**: Deploy storage service (configures SQS and notification client)
- **`deploy-storage-api-discovery`**: Deploy discovery service (includes notification service endpoints)
- **`deploy-k8s`**: Create Kubernetes cluster and SQS infrastructure

## Troubleshooting

### Common Issues

1. **RabbitMQ Not Ready**: Check if the RabbitMQ pod is running and has sufficient resources
2. **Image Pull Errors**: Verify the registry secret is created and NGC API key is valid
3. **Connection Refused**: Ensure RabbitMQ is fully started before event services try to connect

### Verification Commands

```bash
# Check all notification pods
kubectl get pods -n storage-api -l "app.kubernetes.io/name in (rabbitmq,event-aggregation-service,event-consumer-service)"

# Check RabbitMQ status
kubectl get statefulset rabbitmq -n storage-api

# View event service logs
kubectl logs -n storage-api -l app.kubernetes.io/name=event-aggregation-service
kubectl logs -n storage-api -l app.kubernetes.io/name=event-consumer-service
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
