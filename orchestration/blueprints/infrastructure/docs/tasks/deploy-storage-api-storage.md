# Deploy Storage API Storage Task

## Overview

The `deploy-storage-api-storage` task deploys the Storage API Storage Service into an existing Kubernetes cluster using Helm. This service provides S3-compatible storage access with optional integration with the notification stack for real-time storage event delivery.

## Configuration

The `deploy-storage-api-storage` task configuration is defined under the `tasks.deploy-storage-api-storage` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-storage-api-storage:
    skip: false
    name: "storage-api-storage-service"
    namespace: "storage-api"
    chart: "ngc/storage-service"
    repo: "https://helm.ngc.nvidia.com/your-ngc-org/your-repository"
    version: ""                      # Empty = latest; set to pin a specific version
    registry_secret:
      enabled: true
      name: "regcred"
    s3_buckets:
      - endpoint: "my-bucket.s3.us-west-2.amazonaws.com"
        # Uses default env vars: AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY
      - endpoint: "another-bucket.s3.us-west-2.amazonaws.com"
        access_key_id_env_var: "ANOTHER_BUCKET_ACCESS_KEY_ID"
        secret_access_key_env_var: "ANOTHER_BUCKET_SECRET_ACCESS_KEY"
        sns_arn: "arn:aws:sns:us-west-2:123456789:my-topic"  # Optional: for event notifications
    irsa:
      enabled: true
      s3_bucket_hosts:
        - "irsa-bucket.s3.us-west-2.amazonaws.com"
    aws_secrets:
      enabled: true
      name: "storage-service-secrets"
    notifications:
      enabled: true
      sqs:
        queue_url: "https://sqs.us-west-2.amazonaws.com/..."
      notification_client:
        endpoint: "http://event-aggregation-service:50051"
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | Skip deploying the storage service |
| `name` | string | `"storage-api-storage-service"` | No | Helm release name |
| `namespace` | string | `"storage-api"` | No | Kubernetes namespace to deploy into |
| `chart` | string | `""` | Yes | User-supplied Helm chart reference |
| `repo` | string | `""` | Yes | Helm repository URL |
| `version` | string | `""` (latest) | No | Chart version to pin (empty = latest) |
| `work_dir` | string | `"storage-api-storage-workspace"` | No | Scratch directory for charts and values |
| `ngc_repo_token` | string | - | No | NGC API token (uses `ngc.api_key` if not set) |
| `values` | map | `{}` | No | Additional Helm values to merge |

### Registry Secret Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `registry_secret.enabled` | boolean | `true` | No | Enable docker-registry secret creation |
| `registry_secret.name` | string | `"regcred"` | No | Name of the registry secret |
| `registry_secret.server` | string | `"nvcr.io"` | No | Docker registry server |
| `registry_secret.username` | string | `"$oauthtoken"` | No | Registry username |

### S3 Buckets Configuration

The `s3_buckets` array configures which S3 buckets the storage service should have access to. Each bucket specifies its endpoint and the environment variables containing its credentials.

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `s3_buckets` | list | - | **Yes** | List of S3 buckets to configure (at least one required) |
| `s3_buckets[].endpoint` | string | - | **Yes** | S3 bucket endpoint (e.g., `mybucket.s3.us-west-2.amazonaws.com`) |
| `s3_buckets[].access_key_id_env_var` | string | `"AWS_ACCESS_KEY_ID"` | No | Environment variable name containing the access key ID |
| `s3_buckets[].secret_access_key_env_var` | string | `"AWS_SECRET_ACCESS_KEY"` | No | Environment variable name containing the secret access key |
| `s3_buckets[].sns_arn` | string | - | No | SNS topic ARN for event notifications. Only one bucket may specify this. |

**Validation Rules:**

- At least one S3 bucket must be configured
- Each bucket must have an `endpoint`
- At most one bucket may have `sns_arn` (the storage service can only poll one SQS queue)
- When `notifications_enabled=true` in `deploy-k8s`, either `auto_create_s3_bucket.enabled=true` OR one bucket must have `sns_arn`

**Example with multiple buckets:**

```yaml
s3_buckets:
  # Bucket using default AWS credentials
  - endpoint: "my-bucket.s3.us-west-2.amazonaws.com"
  
  # Bucket with custom credential env vars
  - endpoint: "perf-test-content.s3.us-west-2.amazonaws.com"
    access_key_id_env_var: "PERF_TEST_AWS_ACCESS_KEY_ID"
    secret_access_key_env_var: "PERF_TEST_AWS_SECRET_ACCESS_KEY"
  
  # Bucket with SNS notifications (for existing bucket with SNS topic)
  - endpoint: "shared-storage.s3.us-west-2.amazonaws.com"
    sns_arn: "arn:aws:sns:us-west-2:123456789:storage-events"
```

### IRSA Configuration (IAM Roles for Service Accounts)

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `irsa.enabled` | boolean | - | No | Enable IRSA-based role authentication (auto-enabled if `deploy-k8s` has storage roles) |
| `irsa.base_role_arn` | string | - | No | Base role ARN for service account annotation (auto-populated from `deploy-k8s`) |
| `irsa.access_role_arn` | string | - | No | Access role ARN to assume for S3 access (auto-populated from `deploy-k8s`) |
| `irsa.role_session_name` | string | `"storage-service-session"` | No | Session name for assumed role |
| `irsa.role_session_duration` | string | - | No | Session duration (e.g., `"2h"`, auto-populated from `deploy-k8s`) |
| `irsa.external_id` | string | - | No | External ID for assuming the role (auto-populated from `deploy-k8s`) |
| `irsa.service_account_name` | string | `"storage-service"` | No | Kubernetes service account name |
| `irsa.s3_bucket_hosts` | list | `[]` | No | S3 bucket hosts to configure with IRSA role-based auth |

### AWS Secrets Configuration

The `aws_secrets` configuration controls creation of a Kubernetes secret containing AWS credentials. The credentials are read from environment variables specified in the `s3_buckets` configuration.

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `aws_secrets.enabled` | boolean | `true` | No | Enable creation of AWS secrets |
| `aws_secrets.name` | string | `"storage-service-secrets"` | No | Name of the Kubernetes secret to create for AWS credentials |

**How credentials are collected:**

The task automatically collects all unique environment variable names from `s3_buckets[].access_key_id_env_var` and `s3_buckets[].secret_access_key_env_var`, reads their values from the environment, and creates a Kubernetes secret containing them.

For example, with this configuration:

```yaml
s3_buckets:
  - endpoint: "bucket1.s3.us-west-2.amazonaws.com"
    # Uses defaults: AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY
  - endpoint: "bucket2.s3.us-west-2.amazonaws.com"
    access_key_id_env_var: "BUCKET2_KEY"
    secret_access_key_env_var: "BUCKET2_SECRET"
```

The secret will contain four keys: `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `BUCKET2_KEY`, and `BUCKET2_SECRET`.

### Notifications Configuration

The notifications configuration integrates the storage service with the notification stack. When configured, the storage service polls SQS for storage events and forwards them to the event-aggregation-service.

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `notifications.enabled` | boolean | - | No | Enable notification integration (auto-enabled if `deploy-k8s` has SQS queue URL) |
| `notifications.sqs.enabled` | boolean | - | No | Enable SQS event polling (auto-enabled if `queue_url` is set) |
| `notifications.sqs.queue_url` | string | - | No | SQS queue URL to poll (auto-populated from `deploy-k8s`) |
| `notifications.notification_client.enabled` | boolean | - | No | Enable notification client (auto-enabled if `deploy-notifications` ran) |
| `notifications.notification_client.endpoint` | string | - | No | Event-aggregation-service endpoint (auto-populated from `deploy-notifications`) |

## Auto-Configuration from Previous Tasks

The storage service automatically configures itself using results from previous tasks in the workflow:

### From `deploy-k8s`

When `deploy-k8s` creates notification infrastructure, the following are auto-populated:

| Source | Destination |
|--------|-------------|
| `deploy-k8s.eks.notifications_sqs_queue_url` | `notifications.sqs.queue_url` |
| `deploy-k8s.eks.notifications_s3_bucket_name` | Added to S3 endpoints with static credentials |
| `deploy-k8s.eks.storage_service_role_arn` | `irsa.base_role_arn` |
| `deploy-k8s.eks.storage_access_role_arn` | `irsa.access_role_arn` |

### From `deploy-notifications`

When `deploy-notifications` runs, the following are auto-populated:

| Source | Destination |
|--------|-------------|
| `deploy-notifications.event_aggregation_service_grpc_host` | Used to construct `notifications.notification_client.endpoint` |
| `deploy-notifications.event_aggregation_service_grpc_port` | Used to construct `notifications.notification_client.endpoint` |

## S3 Endpoint Configuration

The storage service supports multiple S3 endpoints with different authentication methods:

1. **Static Credentials**: Uses `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` environment variables
2. **IRSA (Role-based)**: Uses IAM role assumption via service account

### Auto-Added S3 Bucket

When `deploy-k8s` creates a new S3 bucket (`auto_create_s3_bucket.enabled=true`), it is automatically added to the storage service's S3 endpoints with static credentials:

```yaml
# Auto-generated endpoint for {name_prefix}{cluster_name}-s3 bucket
# Default name_prefix is "dante-"
s3Endpoints:
  "dante-my-cluster-s3.s3.us-west-2.amazonaws.com":
    accessKeyId: "${AWS_ACCESS_KEY_ID}"
    secretAccessKey: "${AWS_SECRET_ACCESS_KEY}"
```

### IRSA Endpoints

For buckets configured in `irsa.s3_bucket_hosts`, role-based authentication is used:

```yaml
s3Endpoints:
  "my-bucket.s3.us-west-2.amazonaws.com":
    assumedRoleArn: "arn:aws:iam::123456789012:role/storage-access-role"
    assumedRoleSessionName: "storage-service-session"
```

## Examples

### Basic Deployment (Auto-Configured)

When used after `deploy-k8s` and `deploy-notifications`, most settings are auto-configured:

```yaml
global:
  environment: eks

ngc:
  api_key: "your-ngc-api-key"

aws:
  region: "us-west-2"
  access_key: "AKIA..."
  secret_access_key: "..."

tasks:
  deploy-k8s:
    cluster_name: "my-cluster"
    eks:
      omniverse_stack: "ovonsm"
      notifications:
        auto_create_s3_bucket:
          enabled: true
        notifications_enabled: true

  deploy-notifications:
    enabled: true

  deploy-storage-api-storage:
    s3_buckets:
      - endpoint: "my-content-bucket.s3.us-west-2.amazonaws.com"
    # SQS queue URL, auto-created S3 bucket, and notification endpoint are auto-configured
```

### With Multiple S3 Buckets

```yaml
tasks:
  deploy-storage-api-storage:
    s3_buckets:
      # Default bucket using AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY
      - endpoint: "primary-bucket.s3.us-west-2.amazonaws.com"
      
      # Bucket with separate credentials
      - endpoint: "perf-test-content.s3.us-west-2.amazonaws.com"
        access_key_id_env_var: "PERF_TEST_AWS_ACCESS_KEY_ID"
        secret_access_key_env_var: "PERF_TEST_AWS_SECRET_ACCESS_KEY"
```

### With Custom S3 Buckets (IRSA)

For buckets that should use IAM role-based authentication instead of static credentials:

```yaml
tasks:
  deploy-storage-api-storage:
    s3_buckets:
      - endpoint: "static-creds-bucket.s3.us-west-2.amazonaws.com"
    irsa:
      enabled: true
      s3_bucket_hosts:
        - "irsa-bucket-1.s3.us-west-2.amazonaws.com"
        - "irsa-bucket-2.s3.us-west-2.amazonaws.com"
```

### With Existing SNS Topic

When using an existing S3 bucket that publishes events to an SNS topic, specify the `sns_arn` on that bucket. The SQS queue created by `deploy-k8s` will subscribe to this SNS topic:

```yaml
tasks:
  deploy-k8s:
    cluster_name: "my-cluster"
    eks:
      omniverse_stack: "ovonsm"
      notifications:
        auto_create_s3_bucket:
          enabled: false  # Not creating a new bucket
        notifications_enabled: true  # But still want SQS queue

  deploy-notifications:
    enabled: true

  deploy-storage-api-storage:
    s3_buckets:
      # Bucket with SNS topic for event notifications
      - endpoint: "shared-storage.s3.us-west-2.amazonaws.com"
        sns_arn: "arn:aws:sns:us-west-2:123456789:storage-events-topic"
      # Additional buckets without notifications
      - endpoint: "other-content.s3.us-west-2.amazonaws.com"
```

### Manual Configuration (No Auto-Configuration)

```yaml
tasks:
  deploy-storage-api-storage:
    notifications:
      enabled: true
      sqs:
        enabled: true
        queue_url: "https://sqs.us-west-2.amazonaws.com/123456789012/my-events-queue"
      notification_client:
        enabled: true
        endpoint: "http://event-aggregation-service.storage-api.svc.cluster.local:50051"
```

### With Custom Helm Values

```yaml
tasks:
  deploy-storage-api-storage:
    values:
      resources:
        limits:
          memory: "2Gi"
          cpu: "1000m"
      config:
        storage:
          smallObjectCache:
            smallObjectSize: "2MiB"
```

## Prerequisites

- **Kubernetes Cluster**: A running cluster with kubectl access
- **NGC API Key**: Valid NGC API key with access to the storage-api-staging repository
- **AWS Credentials**: For S3 access (static credentials or IRSA role)
- **deploy-k8s**: Should run first if using notification infrastructure
- **deploy-notifications**: Should run first if using notification services

## How It Works

The `deploy-storage-api-storage` task performs the following operations:

1. **Auto-Configuration**: Reads results from `deploy-k8s` and `deploy-notifications` to auto-populate settings
2. **Namespace Setup**: Creates the target namespace if it doesn't exist
3. **Registry Secret**: Creates a docker-registry secret for pulling images from nvcr.io
4. **AWS Secrets**: Creates Kubernetes secrets with AWS credentials
5. **S3 Endpoints**: Configures S3 endpoints with appropriate authentication (static or IRSA)
6. **Notification Integration**: Configures SQS polling and notification client if enabled
7. **Helm Install**: Deploys the storage-service chart with merged values

### Event Flow

When notifications are enabled:

```
S3 Bucket → SQS Queue → Storage Service → Event Aggregation Service → Event Consumer Service → Clients
```

1. S3 sends object create/delete events to SQS (directly or via SNS)
2. Storage service polls SQS for events
3. Storage service forwards events to event-aggregation-service via gRPC
4. Event-aggregation-service aggregates and delivers to event-consumer-service
5. Event-consumer-service delivers events to subscribed clients

## Output

The task returns an empty `Result` object. The deployment is considered successful if Helm install completes without errors.

## Related Tasks

- **`deploy-k8s`**: Creates cluster and notification infrastructure (SQS, S3 bucket)
- **`deploy-notifications`**: Deploys notification services (RabbitMQ, event services)
- **`deploy-storage-api-discovery`**: Deploys discovery service (includes notification endpoints)

## Troubleshooting

### Common Issues

1. **SQS Access Denied**: Verify AWS credentials have permissions to receive/delete SQS messages
2. **S3 Access Denied**: Check IRSA role or static credentials have S3 read permissions
3. **Notification Client Connection Refused**: Ensure `deploy-notifications` has completed and services are running
4. **Image Pull Errors**: Verify registry secret is created and NGC API key is valid

### Verification Commands

```bash
# Check storage service pods
kubectl get pods -n storage-api -l app.kubernetes.io/name=storage-service

# Check storage service logs
kubectl logs -n storage-api -l app.kubernetes.io/name=storage-service

# Check SQS polling status (look for "sqs" in logs)
kubectl logs -n storage-api -l app.kubernetes.io/name=storage-service | grep -i sqs

# Check notification client status
kubectl logs -n storage-api -l app.kubernetes.io/name=storage-service | grep -i notification
```

### Debug ConfigMap

The storage service configuration can be inspected via the ConfigMap:

```bash
kubectl get configmap -n storage-api storage-service-config -o yaml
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
