# Deploy K8s Task

## Overview

The `deploy-k8s` task is responsible for deploying and configuring Kubernetes clusters across various cloud providers. This task supports EKS, AKS, MicroK8s, and NVCF BYOC deployments with TLS configuration and cluster-specific settings.

## Configuration

The `deploy-k8s` task configuration is defined under the `tasks.deploy-k8s` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-k8s:
    skip: false                         # Optional: Skip this task entirely
    cluster_name: "my-cluster"          # Name of the cluster
    gpu_nodes: 1                        # Number of GPU nodes
    compute_nodes: 2                    # Number of non-GPU nodes
    output_kubeconfig: "kubeconfig.yaml"  # Output path for kubeconfig
    resource_owner_email: "user@example.com"  # Resource owner email
    skip_apply: false                   # Skip applying the configuration
    tls:                                # TLS configuration
      enabled: true
      secret_name: "sessions-tls-secret"
      dns_names: ["localhost"]
      type: "literal"
      namespace: "omni-streaming"
      cert_path: "./certs/cert.pem"
      key_path: "./certs/key.pem"
      chain_path: "./certs/fullchain.pem"
    eks:                                # EKS-specific configuration
      omniverse_stack: "ovonsm"
      use_lbm: false
      base_domain: "example.com"
      availability_zones: ["us-west-2a", "us-west-2b"]  # Optional: specify AZs
      node_ami_id: "ami-12345678"                       # Optional: override AMI
      compute_instance_type: "m5.large"                 # Optional: override compute instance type
      gpu_instance_type: "g4dn.xlarge"                  # Optional: override GPU instance type
      enable_cloudwatch_observability: true             # Optional: enable CloudWatch Observability addon
      enable_ebs_csi_driver: true                       # Optional: enable AWS EBS CSI driver
      cluster_version: "1.28"                           # Optional: override k8s version
    aks:                                # AKS-specific configuration
      resource_group_name: "my-resource-group"
      base_domain: "example.com"
      kubernetes_version: "1.35.1"      # Optional: override AKS control plane version
      subscription_id: "subscription-id"
      tenant_id: "tenant-id"
      client_id: "client-id"
      client_secret: "client-secret"
      cluster_name: "my-aks-cluster"
```

### Global Parameters


| Parameter              | Type    | Default             | Required | Description                                               |
| ---------------------- | ------- | ------------------- | -------- | --------------------------------------------------------- |
| `skip`                 | boolean | `false`             | No       | When set to `true`, the entire task is skipped            |
| `cluster_name`         | string  | -                   | No       | Name of the Kubernetes cluster                            |
| `gpu_nodes`            | integer | `1`                 | No       | Number of GPU nodes in the cluster                        |
| `compute_nodes`        | integer | `2`                 | No       | Number of non-GPU nodes in the cluster                    |
| `output_kubeconfig`    | string  | `"kubeconfig.yaml"` | No       | Path to the output kubeconfig file                        |
| `resource_owner_email` | string  | -                   | No       | Email of the resource owner                               |
| `skip_apply`           | boolean | `false`             | No       | If true, skips just the apply step. Run at your own risk. |


### TLS Configuration


| Parameter     | Type    | Default                 | Required | Description                                                                                                                                                       |
| ------------- | ------- | ----------------------- | -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `enabled`     | boolean | `false`                 | No       | Enable TLS configuration                                                                                                                                          |
| `secret_name` | string  | `"sessions-tls-secret"` | No       | Name of the TLS secret                                                                                                                                            |
| `dns_names`   | list    | `["localhost"]`         | No       | DNS names for the TLS certificate                                                                                                                                 |
| `type`        | string  | `"literal"`             | No       | How to setup TLS in this cluster (literal, self-signed, acm, etc.)                                                                                                |
| `namespace`   | string  | `"omni-streaming"`      | No       | Namespace where the TLS secrets are created                                                                                                                       |
| `cert_path`   | string  | -                       | No       | Path to certificate file (for literal type)                                                                                                                       |
| `key_path`    | string  | -                       | No       | Path to key file (for literal type)                                                                                                                               |
| `chain_path`  | string  | -                       | No       | The fullchain cert.pem file. Preferred over cert.pem, so we can include our CA's intermediate certs without expecting them to be pre-installed on a user's system |
| `ca_dst_path` | string  | `"./ca.pem"`            | No       | Destination path for CA certificate (for self-signed type)                                                                                                        |


### EKS Configuration


| Parameter                                         | Type    | Default    | Required | Description                                                                                                                                                                              |
| ------------------------------------------------- | ------- | ---------- | -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `omniverse_stack`                                 | string  | `"ovonsm"`   | No       | kas or ovonsm                                                                                                                                                                             |
| `use_lbm`                                         | boolean | `false`    | No       | Use Load Balancer Manager                                                                                                                                                                |
| `base_domain`                                     | string  | -          | No       | Base domain for the cluster                                                                                                                                                              |
| `availability_zones`                              | list    | -          | No       | List of availability zones to use for the cluster                                                                                                                                        |
| `node_ami_id`                                     | string  | -          | No       | AMI ID for EKS nodes. If empty, uses latest EKS-optimized AMI for the region                                                                                                             |
| `compute_instance_type`                           | string  | -          | No       | Override instance type for the 'compute' node pool                                                                                                                                       |
| `gpu_instance_type`                               | string  | -          | No       | Override instance type for the 'gpu' node pool                                                                                                                                           |
| `enable_cloudwatch_observability`                 | boolean | `true`     | No       | Enable the Amazon CloudWatch Observability addon and logging stack (defaults to true if not set)                                                                                         |
| `enable_ebs_csi_driver`                           | boolean | `true`     | No       | Enable the AWS EBS CSI driver addon and storage classes (defaults to true if not set)                                                                                                    |
| `cluster_version`                                 | string  | -          | No       | The version of k8s to install the stack into. If not passed, uses the default version provided by our terraform layer                                                                    |
| `storage_enabled`                                 | boolean | `true`     | No       | Enable storage service IAM roles for S3 access                                                                                                                                           |
| `notifications.auto_create_s3_bucket.enabled`     | boolean | `false`    | No       | Create a new S3 bucket for storage notifications                                                                                                                                         |
| `notifications.auto_create_s3_bucket.name_prefix` | string  | `"dante-"` | No       | Prefix for bucket name. Bucket name = `{name_prefix}{cluster_name}-s3`                                                                                                                   |
| `notifications.notifications_enabled`             | boolean | `false`    | No       | Create SQS queue for storage event notifications                                                                                                                                         |
| `node_group`                                      | map     | -          | No       | Named EKS node pools. Use `mig_enabled: true` to label a pool for MIG; the pool’s **key** must be the same name you use under `tasks.deploy-gpu-operator.mig`. See **MIG on EKS** below. |


### MIG on EKS (node pools)

Define one or more GPU node groups with `mig_enabled: true`. Dante adds the labels needed to pair each pool with `[deploy-gpu-operator](./deploy-gpu-operator.md)` (`workload-type=mig`, `node-group=<pool name>`, and `nvidia.com/device-plugin.config`).

**Example: two MIG pools (mixed geometry vs homogeneous)** — same layout as the `workspaces/eks-mig/dante.yaml` sample, with a generic GPU class and network-friendly labels:

```yaml
tasks:
  deploy-k8s:
    environment: "eks"
    resource_owner_email: "user@example.com"
    eks:
      availability_zones: ["us-west-2a", "us-west-2b", "us-west-2c"]
      base_domain: "example.com"
      region: "us-west-2"
      resource_owner_email: "user@example.com"
      omniverse_stack: "ovonsm"
      node_group:
        compute:
          instance_type: m5.8xlarge
          desired_capacity: 2
          max_capacity: 2
          min_capacity: 2
          labels:
            node-type: compute
        mixed-mig:
          mig_enabled: true
          instance_type: g7e.4xlarge
          desired_capacity: 1
          max_capacity: 1
          min_capacity: 1
          labels:
            node-type: gpu
            nvidia.com/gpu: "true"
#NOTE: A cluster can only have mixed strategy node groups OR single strategy node groups, due to a limitation of the gpu-operator. 
#NOTE: Use "single" strategy node groups for KAS deployments.
        single-mig:
          mig_enabled: true
          instance_type: g7e.4xlarge
          desired_capacity: 1
          max_capacity: 1
          min_capacity: 1
          labels:
            node-type: gpu
            nvidia.com/gpu: "true"
```

`mixed-mig` and `single-mig` here are **arbitrary pool keys**; they must match the keys under `tasks.deploy-gpu-operator.mig` in the same `dante.yaml` (for example `mixed-mig: { type: mixed, profiles: [...] }` and `single-mig: { type: single, profiles: [...] }`).

```yaml
#NOTE: A cluster can only have mixed strategy node groups OR single strategy node groups, due to a limitation of the gpu-operator. 
#NOTE: Use "single" strategy node groups for KAS deployments.
```

### Autoscaling (EKS/OVONSM Only)

When the `eks.autoscaling` block is present, the deploy-k8s task enables enhanced auto-scaling for EKS node groups and passes options to the ovonsm Terraform module (`iac/k8s_deployment/aws/ovonsm`). This adds CloudWatch-based scale-up/scale-down for compute and GPU node pools. Omit the block to leave autoscaling disabled (Terraform defaults).


| Parameter                                      | Type    | Default                                   | Required | Description                                              |
| ---------------------------------------------- | ------- | ----------------------------------------- | -------- | -------------------------------------------------------- |
| `autoscaling.enabled`                          | boolean | `true`                                    | No       | Enable enhanced auto-scaling (when block is present)     |
| `autoscaling.cooldown_period`                  | integer | `300`                                     | No       | Cooldown period for scale operations in seconds          |
| `autoscaling.scale_up_threshold`               | integer | `70`                                      | No       | CPU utilization percentage to trigger scale up (0-100)   |
| `autoscaling.scale_down_threshold`             | integer | `30`                                      | No       | CPU utilization percentage to trigger scale down (0-100) |
| `autoscaling.enable_spot_instances`            | boolean | `false`                                   | No       | Use spot instances for cost optimization                 |
| `autoscaling.spot_instance_percentage`         | integer | `0`                                       | No       | Percentage of spot instances (0-100)                     |
| `autoscaling.polling_interval`                 | integer | `30`                                      | No       | Polling interval for scaling metrics in seconds          |
| `autoscaling.gpu_enabled`                      | boolean | `true`                                    | No       | Enable GPU node auto-scaling                             |
| `autoscaling.gpu_min_nodes`                    | integer | `0`                                       | No       | Minimum GPU nodes for autoscaling                        |
| `autoscaling.gpu_max_nodes`                    | integer | `10`                                      | No       | Maximum GPU nodes for autoscaling                        |
| `autoscaling.compute_enabled`                  | boolean | `true`                                    | No       | Enable compute node auto-scaling                         |
| `autoscaling.compute_min_nodes`                | integer | `1`                                       | No       | Minimum compute nodes for autoscaling                    |
| `autoscaling.compute_max_nodes`                | integer | `20`                                      | No       | Maximum compute nodes for autoscaling                    |
| `autoscaling.metrics`                          | list    | `["CPUUtilization", "MemoryUtilization"]` | No       | CloudWatch metrics used for scaling                      |
| `autoscaling.enable_predictive_scaling`        | boolean | `false`                                   | No       | Enable predictive scaling from historical data           |
| `autoscaling.predictive_scaling_forecast_days` | integer | `7`                                       | No       | Days to forecast for predictive scaling                  |
| `autoscaling.notification_topic_arn`           | string  | -                                         | No       | SNS topic ARN for autoscaling notifications              |
| `autoscaling.enable_alerts`                    | boolean | `true`                                    | No       | Enable CloudWatch alarms for scale events                |


**Example: enable autoscaling with custom thresholds**

```yaml
tasks:
  deploy-k8s:
    cluster_name: "my-ovonsm-cluster"
    gpu_nodes: 1
    compute_nodes: 2
    eks:
      omniverse_stack: "ovonsm"
      base_domain: "example.com"
      autoscaling:
        enabled: true
        scale_up_threshold: 80
        scale_down_threshold: 20
        cooldown_period: 300
        compute_min_nodes: 2
        compute_max_nodes: 10
```

### Notification Infrastructure (EKS/OVONSM Only)

The `notifications` configuration creates AWS infrastructure for storage event notifications. This is used in conjunction with `deploy-notifications` and `deploy-storage-api-storage` to enable real-time storage event delivery.

**There are four configuration scenarios:**


| Scenario                         | `auto_create_s3_bucket.enabled` | `notifications_enabled` | SNS ARN Source                                    | Result                                                       |
| -------------------------------- | ------------------------------- | ----------------------- | ------------------------------------------------- | ------------------------------------------------------------ |
| **Default**                      | `false`                         | `false`                 | -                                                 | No infrastructure created                                    |
| **Bucket Only**                  | `true`                          | `false`                 | -                                                 | Creates S3 bucket only (for storage, no event notifications) |
| **New Bucket + Notifications**   | `true`                          | `true`                  | -                                                 | Creates S3 bucket + SQS queue, wires S3→SQS directly         |
| **Existing SNS + Notifications** | `false`                         | `true`                  | `deploy-storage-api-storage.s3_buckets[].sns_arn` | Creates SQS queue subscribed to SNS topic                    |


**Scenario Details:**

1. **New Bucket + Notifications** (`auto_create_s3_bucket.enabled=true`, `notifications_enabled=true`):
  - Creates a new S3 bucket named `{name_prefix}{cluster_name}-s3` (default: `dante-{cluster_name}-s3`)
  - Creates an SQS queue named `dante-{cluster_name}-events`
  - Configures S3 bucket notifications to send create/delete events directly to SQS
  - No SNS topic is used - events flow directly from S3 to SQS
  - The storage service polls SQS and forwards events to the notification services
2. **Existing SNS + Notifications** (`auto_create_s3_bucket.enabled=false`, `notifications_enabled=true`):
  - Creates an SQS queue named `dante-{cluster_name}-events`
  - Subscribes the SQS queue to the SNS topic specified in `deploy-storage-api-storage.s3_buckets[].sns_arn`
  - Use this when you have existing S3 buckets publishing to an SNS topic
  - The storage service polls SQS and forwards events to the notification services
  - **Note:** One bucket in `s3_buckets` must have `sns_arn` specified
3. **Bucket Only** (`auto_create_s3_bucket.enabled=true`, `notifications_enabled=false`):
  - Creates only the S3 bucket named `{name_prefix}{cluster_name}`
  - No SQS queue is created
  - Use this when you need additional S3 storage but don't need event notifications

### AKS Configuration


| Parameter             | Type   | Default   | Required | Description                                                                                                                                                                                                                                                                                                                                                                   |
| --------------------- | ------ | --------- | -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `resource_group_name` | string | -         | Yes      | The Azure Resource Group to deploy the AKS cluster in                                                                                                                                                                                                                                                                                                                         |
| `base_domain`         | string | -         | No       | Base domain for the cluster                                                                                                                                                                                                                                                                                                                                                   |
| `subscription_id`     | string | -         | Yes      | The Azure Subscription ID to deploy the AKS cluster in                                                                                                                                                                                                                                                                                                                        |
| `tenant_id`           | string | -         | Yes      | The Azure Tenant ID to deploy the AKS cluster in                                                                                                                                                                                                                                                                                                                              |
| `client_id`           | string | -         | Yes      | The Azure Client ID to deploy the AKS cluster in                                                                                                                                                                                                                                                                                                                              |
| `client_secret`       | string | -         | Yes      | The Azure Client Secret to deploy the AKS cluster in                                                                                                                                                                                                                                                                                                                          |
| `cluster_name`        | string | -         | Yes      | The name of the AKS cluster to deploy                                                                                                                                                                                                                                                                                                                                         |
| `kubernetes_version`  | string | -         | No       | If set, override the AKS Kubernetes version                                                                                                                                                                                                                                                                                                                                   |
| `node_group`          | map    | -         | No       | Named AKS node pools (keys = pool names, max 12 chars). Each entry uses `vm_size` (or `instance_type` as an Azure SKU), `desired_capacity`, `min_capacity`, `max_capacity`, optional `labels`, `taints`, and `mig_enabled` / `mig_gpu_instance_profile` for MIG pools. Omit to use built-in defaults (`gpupool`, `cachepool`, plus `migpool` when `aks.mig.enabled` is true). |
| `mig`                 | object | see below | No       | Legacy defaults for the injected `migpool` when `node_group` is empty and `mig.enabled` is true. Also supplies strategy/driver for `deploy-gpu-operator` on AKS.                                                                                                                                                                                                              |


When `mig_enabled: true` on a pool, Dante applies the same MIG node labels as EKS (`workload-type=mig`, `nvidia.com/gpu=true`, `node-group=<pool>`, `nvidia.com/device-plugin.config=<pool>`, etc.) plus AKS-specific `gpu.nvidia.com/mig.profile` from `mig_gpu_instance_profile` or `aks.mig.gpu_instance_profile`. Pair with `tasks.deploy-gpu-operator` MIG settings as on EKS.

**Terraform:** Existing stacks using fixed `gpupool` / `cachepool` resources are migrated automatically. Clusters that had `enable_mig` / `migpool[0]` should run a one-time `terraform state mv` to `azurerm_kubernetes_cluster_node_pool.pool["migpool"]` (see comments in `dante/iac/k8s_deployment/aks/moved.tf`).

## Examples

### Basic EKS Deployment

```yaml
global:
  environment: eks

aws:
  region: "us-west-2"

tasks:
  deploy-k8s:
    cluster_name: "my-eks-cluster"
    gpu_nodes: 2
    compute_nodes: 2
    output_kubeconfig: "kubeconfig.yaml"
    resource_owner_email: "admin@example.com"
    eks:
      omniverse_stack: "ovonsm"
      use_lbm: false
      base_domain: "example.com"
```

### NVCF BYOC Cluster Deployment

This example will only deploy the EKS cluster and GPU nodes into AWS that supports an NVCF BYOC cluster.
It does not actually install the NVCF Agent, any caches, or sync the cluster with NGC. This part is just
the underlying infrastructure and a bare-minimum kubernetes cluster on top.

```yaml
global:
  environment: nvcf-byoc

ngc:
  org: "your-ngc-org"
  api_key: "nvapi-xxxx"
  team: "your-ngc-team"

aws:
  region: "us-east-2"

tasks:
  deploy-k8s:
    cluster_name: "dante-ci-byoc"
    gpu_nodes: 1
    compute_nodes: 2
    output_kubeconfig: "kubeconfig.yaml"
    resource_owner_email: "admin@example.com"
    eks:
      availability_zones: ["us-east-2a", "us-east-2b", "us-east-2c"]
      node_ami_id: "ami-0c44a99cfe0818fe9"
      compute_instance_type: "m5.large"
      gpu_instance_type: "g4dn.xlarge"

workflows:
  deploy:
    - name: deploy-k8s
```

### OVONSM with New S3 Bucket and Notifications

This example creates a new S3 bucket and SQS queue for storage event notifications. Events flow directly from S3 to SQS without using SNS.

```yaml
global:
  environment: eks

aws:
  region: "us-west-2"

tasks:
  deploy-k8s:
    cluster_name: "my-ovonsm-cluster"
    gpu_nodes: 1
    compute_nodes: 2
    eks:
      omniverse_stack: "ovonsm"
      base_domain: "example.com"
      notifications:
        auto_create_s3_bucket:
          enabled: true
          name_prefix: "dante-"  # Optional: defaults to "dante-"
        notifications_enabled: true

  deploy-storage-api-storage:
    s3_buckets:
      - endpoint: "my-content-bucket.s3.us-west-2.amazonaws.com"
    # Auto-created bucket is automatically added to S3 endpoints
```

### OVONSM with Existing SNS Topic

This example creates an SQS queue that subscribes to an existing SNS topic. The SNS ARN is specified in the `deploy-storage-api-storage.s3_buckets` configuration.

```yaml
global:
  environment: eks

aws:
  region: "us-west-2"

tasks:
  deploy-k8s:
    cluster_name: "my-ovonsm-cluster"
    gpu_nodes: 1
    compute_nodes: 2
    eks:
      omniverse_stack: "ovonsm"
      base_domain: "example.com"
      notifications:
        auto_create_s3_bucket:
          enabled: false  # Not creating new bucket
        notifications_enabled: true  # Create SQS queue

  deploy-storage-api-storage:
    s3_buckets:
      # Bucket with SNS topic - SQS queue will subscribe to this topic
      - endpoint: "shared-storage.s3.us-west-2.amazonaws.com"
        sns_arn: "arn:aws:sns:us-west-2:123456789012:storage-events-topic"
      # Additional bucket without notifications
      - endpoint: "other-content.s3.us-west-2.amazonaws.com"
```

### AKS Deployment with TLS

```yaml
global:
  environment: aks

aks:
  subscription_id: "subscription-id"

tasks:
  deploy-k8s:
    cluster_name: "my-aks-cluster"
    gpu_nodes: 1
    compute_nodes: 2
    output_kubeconfig: "aks-kubeconfig.yaml"
    resource_owner_email: "admin@example.com"
    tls:
      enabled: true
      secret_name: "sessions-tls-secret"
      dns_names: ["example.com", "*.example.com"]
      type: "literal"
      chain_path: "./certs/fullchain.pem"
      key_path: "./certs/key.pem"
    aks:
      resource_group_name: "my-resource-group"
      base_domain: "example.com"
      subscription_id: "subscription-id"
      tenant_id: "tenant-id"
      client_id: "client-id"
      client_secret: "client-secret"
      cluster_name: "my-aks-cluster"
```

### Self-Signed TLS Configuration

```yaml
global:
  environment: eks

tasks:
  deploy-k8s:
    cluster_name: "my-cluster"
    gpu_nodes: 1
    compute_nodes: 2
    tls:
      enabled: true
      type: "self-signed"
      dns_names: ["localhost", "*.local"]
      ca_dst_path: "./ca.pem"
    eks:
      omniverse_stack: "ovonsm"
      base_domain: "example.com"
```

## Output

The `deploy-k8s` task returns a `Result` object containing cluster deployment information:

**Cluster Configuration**

- `KubeConfigPath` - Path to the kubeconfig file
- `ClusterName` - Name of the cluster
- `TLS` - TLS configuration results
- `EKS` - EKS-specific results
- `AKS` - AKS-specific results

**TLS Results Structure:**

```yaml
TLS:
  CertFilename: "./certs/cert.pem"
  KeyFilename: "./certs/key.pem"
  SecretName: "sessions-tls-secret"
```

**EKS Results Structure:**

```yaml
EKS:
  ExternalDNSRoleARN: "arn:aws:iam::123456789012:role/external-dns-role"
  CertificateARN: "arn:aws:acm:us-west-2:123456789012:certificate/cert-id"
  Region: "us-west-2"
  LBMRoleARN: "arn:aws:iam::123456789012:role/lbm-role"  # Only if UseLBM is true
  # Notification infrastructure outputs (when enabled):
  NotificationsSQSQueueURL: "https://sqs.us-west-2.amazonaws.com/123456789012/dante-my-cluster-events"
  NotificationsS3BucketName: "dante-my-cluster-s3"  # Only if auto_create_s3_bucket.enabled is true
```

**AKS Results Structure:**

```yaml
AKS:
  NodeGroups:                          # Resolved pools after defaults and MIG label augmentation (same NodeGroup shape as EKS)
    gpupool:
      instance_type: "Standard_NV36ads_A10_v5"
      desired_capacity: 2
      # ... labels, taints, mig_enabled as configured
  ResourceGroup: "my-resource-group"
  ManagedIdentity: "managed-identity-name"
  CertificateID: "certificate-id"
  Location: "westus2"
  ExternalDNSClientID: "external-dns-client-id"
  SubscriptionID: "subscription-id"
  TenantID: "tenant-id"
  ClientID: "client-id"
  ClientSecret: "client-secret"
  MIGEnabled: true                     # When any pool has mig_enabled
  MIGPoolName: "migpool"               # First MIG pool name (sorted)
  MIGVMSize: "Standard_NC40ads_H100_v5"
  MIGGPUInstanceProfile: "MIG1g"
  MIGStrategy: "single"
  MIGDriverVersion: "580.126.09"
```

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service
- **MicroK8s** - MicroK8s local cluster
- **NVCF-BYOC** - NVIDIA Cloud Functions Bring Your Own Cluster

## Environment-Specific Requirements

### NVCF BYOC Environment

When using the `nvcf-byoc` environment, the following requirements must be met:

- **NGC Configuration**: Valid NGC API key, organization ID, and team name
- **AWS Configuration**: Valid AWS credentials and region
- **Cluster Configuration**: The task will deploy a new EKS cluster using the BYOC Terraform module
- **Instance Types**: Can override default instance types for compute and GPU node pools
- **Availability Zones**: Can specify custom availability zones for the cluster

The BYOC environment is specifically designed for deploying NVIDIA Cloud Functions on customer-managed Kubernetes clusters, providing full control over the infrastructure while maintaining compatibility with NVCF services.

## Task Delegation

This task automatically delegates to `get-kube-config` at the end of its execution to:

1. Retrieve cluster credentials
2. Validate cluster existence
3. Write the kubeconfig file to disk

The `GetKubeConfig` result is available for downstream tasks to use.

## Usage in Workflows

### Complete Deploy Workflow

```yaml
global:
  environment: eks

aws:
  region: "us-west-2"

tasks:
  deploy-k8s:
    cluster_name: "my-cluster"
    gpu_nodes: 2
    compute_nodes: 2
    eks:
      omniverse_stack: "ovonsm"
      base_domain: "example.com"

workflows:
  deploy:
    - name: deploy-k8s           # Automatically calls get-kube-config
    - name: deploy-nvcf-function   # Uses GetKubeConfig result
    - name: validate-system      # Uses GetKubeConfig result
```

### Deploy Workflow with Storage Notifications

```yaml
global:
  environment: eks

aws:
  region: "us-west-2"

tasks:
  deploy-k8s:
    cluster_name: "my-cluster"
    gpu_nodes: 1
    compute_nodes: 2
    eks:
      omniverse_stack: "ovonsm"
      base_domain: "example.com"
      notifications:
        auto_create_s3_bucket:
          enabled: true              # Creates dante-my-cluster-s3 bucket
        notifications_enabled: true   # Creates dante-my-cluster-events SQS queue

  deploy-notifications:
    enabled: true                     # Enable notification services

  deploy-storage-api-storage:
    s3_buckets:
      - endpoint: "my-content.s3.us-west-2.amazonaws.com"
    # SQS queue URL and auto-created S3 bucket are auto-configured from deploy-k8s results

workflows:
  deploy:
    - name: deploy-k8s               # Creates cluster + S3 + SQS
    - name: deploy-notifications     # Deploys RabbitMQ + event services
    - name: deploy-storage-api-storage  # Polls SQS, forwards to notifications
    - name: deploy-storage-api-discovery
```

### Skip Cluster Deployment

```yaml
tasks:
  deploy-k8s:
    skip: true

workflows:
  deploy-app-only:
    - name: get-kube-config      # Manually get existing cluster config
    - name: deploy-nvcf-function
```

## Related Tasks

- `get-kube-config` - Retrieve cluster configuration (called automatically)
- `deploy-nvcf-function` - Application deployment
- `validate-system` - System validation
- `destroy-k8s` - Kubernetes cluster cleanup
- `setup-infra` - Infrastructure setup for BYOC environments
- `deploy-notifications` - Deploy notification services (uses SQS queue created by this task)
- `deploy-storage-api-storage` - Deploy storage service (uses S3 bucket and SQS queue from this task)
