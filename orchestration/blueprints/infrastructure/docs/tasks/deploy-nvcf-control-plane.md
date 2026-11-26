# Deploy NVCF Control Plane Task

## Overview

The `deploy-nvcf-control-plane` task deploys the NVIDIA Cloud Functions (NVCF) control plane infrastructure components to a Kubernetes cluster. This task orchestrates the deployment of multiple microservices including Cassandra, OpenBao, NATS, and various NVCF-specific services required for self-hosted NVCF deployments.

## Configuration

The `deploy-nvcf-control-plane` task configuration is defined under the `tasks.deploy-nvcf-control-plane` section of your `dante.yaml` file.

```yaml
tasks:
  deploy-nvcf-control-plane:
    skip: false
    working_dir: "nvcf-control-plane-workspace"
    registry:
      host: "nvcr.io"
      repository: "your-ngc-org/your-repository"
    secrets:
      create: true
      name: "ngc-registry"
      username: "$oauthtoken"
      password: "${NGC_API_KEY}"
    charts:
      cassandra:
        chart_config:
          disabled: false
          version: "1.0.0"
          namespace: "cassandra-system"
      openbao:
        chart_config:
          disabled: false
          version: "1.0.0"
          namespace: "vault-system"
        sidecar_image_pull_secret:
          username: "$oauthtoken"
          password: "${NGC_API_KEY}"
      nats:
        chart_config:
          disabled: false
          version: "1.0.0"
          namespace: "nats-system"
      apikeys:
        chart_config:
          disabled: false
          version: "1.0.0"
          namespace: "api-keys"
      api:
        chart_config:
          disabled: false
          version: "1.0.0"
          namespace: "nvcf"
        initial_asset_secrets:
          helm:
            hostname: "helm.ngc.nvidia.com"
            name: "helm-registry"
            username: "$oauthtoken"
            password: "${NGC_API_KEY}"
            description: "Helm chart registry access"
          container:
            hostname: "nvcr.io"
            name: "container-registry"
            username: "$oauthtoken"
            password: "${NGC_API_KEY}"
            description: "Container image registry access"
          models:
            hostname: "api.ngc.nvidia.com"
            name: "models-registry"
            username: "$oauthtoken"
            password: "${NGC_API_KEY}"
            description: "Model registry access"
        account_bootstrap_limits:
          max_functions: 50
          max_tasks: 50
          max_telemetries: 10
          max_registry_creds: 10
        account_bootstrap_env:
          nats_region_placement_tag: "dc"
          sidecars_hostname: "nvcr.io"
          sidecars_repository: "your-ngc-org/your-repository"
      invocation:
        chart_config:
          disabled: false
          version: "1.0.0"
          namespace: "nvcf"
      grpcproxy:
        chart_config:
          disabled: false
          version: "1.0.0"
          namespace: "nvcf"
      ess:
        chart_config:
          disabled: false
          version: "1.0.0"
          namespace: "ess"
      notary:
        chart_config:
          disabled: false
          version: "1.0.0"
          namespace: "nvcf"
      sis:
        chart_config:
          disabled: false
          version: "1.0.0"
          namespace: "sis"
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | Skip this task entirely |
| `working_dir` | string | `"nvcf-control-plane-workspace"` | No | Working directory where helm charts and values will be stored |

### Registry Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `registry.host` | string | `"nvcr.io"` | No | Container registry hostname |
| `registry.repository` | string | `""` | Yes | Base repository path |

### Secrets Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `secrets.create` | boolean | `true` | No | Whether to create the image pull secret |
| `secrets.name` | string | `"ngc-registry"` | No | Name of the image pull secret |
| `secrets.username` | string | `"$oauthtoken"` | No | Registry username |
| `secrets.password` | string | - | Yes | Registry password/token (typically NGC API key) |

### Chart Configuration

Each chart supports the following base configuration under `chart_config`:

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `disabled` | boolean | `false` | No | Whether to deploy this chart |
| `version` | string | - | No | Helm chart version to deploy |
| `namespace` | string | Varies by chart | No | Kubernetes namespace for deployment |
| `node_selector` | map | - | No | Node selector labels for pod scheduling |
| `values_overrides` | map | - | No | Additional Helm values to override |

### Available Charts

The following charts can be deployed:

1. **Cassandra** - NoSQL database for NVCF metadata storage
2. **OpenBao** - Secrets management (Vault alternative)
3. **NATS** - Messaging system for inter-service communication
4. **API Keys** - API key management service
5. **API** - Main NVCF API service
6. **Invocation** - Function invocation service
7. **gRPC Proxy** - gRPC proxy service
8. **ESS** - ESS API service
9. **Notary** - Notary service for asset verification
10. **SIS** - SIS service

### API Chart Specific Configuration

The API chart includes additional configuration for bootstrapping the NVCF account:

**Initial Asset Secrets:**

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `initial_asset_secrets.helm.hostname` | string | - | Yes | Helm registry hostname |
| `initial_asset_secrets.helm.name` | string | - | Yes | Secret name for Helm registry |
| `initial_asset_secrets.helm.username` | string | `"$oauthtoken"` | No | Helm registry username |
| `initial_asset_secrets.helm.password` | string | - | Yes | Helm registry password |
| `initial_asset_secrets.container.hostname` | string | - | Yes | Container registry hostname |
| `initial_asset_secrets.container.name` | string | - | Yes | Secret name for container registry |
| `initial_asset_secrets.container.username` | string | `"$oauthtoken"` | No | Container registry username |
| `initial_asset_secrets.container.password` | string | - | Yes | Container registry password |
| `initial_asset_secrets.models.hostname` | string | - | Yes | Models registry hostname |
| `initial_asset_secrets.models.name` | string | - | Yes | Secret name for models registry |
| `initial_asset_secrets.models.username` | string | `"$oauthtoken"` | No | Models registry username |
| `initial_asset_secrets.models.password` | string | - | Yes | Models registry password |

**Account Bootstrap Limits:**

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `account_bootstrap_limits.max_functions` | integer | `50` | No | Maximum number of functions allowed |
| `account_bootstrap_limits.max_tasks` | integer | `50` | No | Maximum number of tasks allowed |
| `account_bootstrap_limits.max_telemetries` | integer | `10` | No | Maximum number of telemetries allowed |
| `account_bootstrap_limits.max_registry_creds` | integer | `10` | No | Maximum number of registry credentials allowed |

**Account Bootstrap Environment:**

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `account_bootstrap_env.nats_region_placement_tag` | string | `"dc"` | No | NATS region placement tag |
| `account_bootstrap_env.sidecars_hostname` | string | `"nvcr.io"` | No | Hostname for sidecar images |
| `account_bootstrap_env.sidecars_repository` | string | `""` | Yes | Repository path for sidecar images |

### OpenBao Chart Specific Configuration

**Sidecar Image Pull Secret:**

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `sidecar_image_pull_secret.username` | string | `"$oauthtoken"` | No | Registry username for sidecar images |
| `sidecar_image_pull_secret.password` | string | - | Yes | Registry password/token for sidecar images |

## Examples

### Basic NVCF Control Plane Deployment

```yaml
global:
  environment: eks

ngc:
  org: "your-org-id"
  api_key: "nvapi-xxxxx"
  team: "your-team"

aws:
  region: "us-west-2"

tasks:
  deploy-nvcf-control-plane:
    working_dir: "nvcf-workspace"
    registry:
      host: "nvcr.io"
      repository: "your-org/ncp"
    secrets:
      create: true
      name: "ngc-registry"
      username: "$oauthtoken"
      password: "${NGC_API_KEY}"
    charts:
      cassandra:
        chart_config:
          version: "1.0.0"
      openbao:
        chart_config:
          version: "1.0.0"
        sidecar_image_pull_secret:
          username: "$oauthtoken"
          password: "${NGC_API_KEY}"
      api:
        chart_config:
          version: "1.0.0"
        initial_asset_secrets:
          helm:
            hostname: "helm.ngc.nvidia.com"
            name: "helm-registry"
            username: "$oauthtoken"
            password: "${NGC_API_KEY}"
          container:
            hostname: "nvcr.io"
            name: "container-registry"
            username: "$oauthtoken"
            password: "${NGC_API_KEY}"
```

### Selective Chart Deployment

```yaml
tasks:
  deploy-nvcf-control-plane:
    charts:
      cassandra:
        chart_config:
          disabled: false
      openbao:
        chart_config:
          disabled: false
      nats:
        chart_config:
          disabled: false
      api:
        chart_config:
          disabled: false
      # Disable optional services
      ess:
        chart_config:
          disabled: true
      notary:
        chart_config:
          disabled: true
```

### Custom Node Selectors

```yaml
tasks:
  deploy-nvcf-control-plane:
    charts:
      cassandra:
        chart_config:
          node_selector:
            workload: "database"
            node-type: "compute"
      api:
        chart_config:
          node_selector:
            workload: "api"
            node-type: "compute"
```

### Custom Resource Limits

```yaml
tasks:
  deploy-nvcf-control-plane:
    charts:
      api:
        account_bootstrap_limits:
          max_functions: 100
          max_tasks: 100
          max_telemetries: 20
          max_registry_creds: 20
```

## Output

The `deploy-nvcf-control-plane` task returns a `Result` object containing:

```yaml
DeployNvcfControlPlane:
  APIToken: "generated-api-token"
  AdminToken: "generated-admin-jwt-token"
```

| Field | Type | Description |
|-------|------|-------------|
| `APIToken` | string | Generated API token for making NVCF API calls |
| `AdminToken` | string | Generated admin JWT token for administrative operations |

## Deployment Order

The task deploys charts in the following order to ensure proper dependencies:

1. **Cassandra** - Database must be available first
2. **OpenBao** - Secrets management
3. **NATS** - Messaging infrastructure
4. **API Keys** - Authentication service
5. **SIS** - Supporting service
6. **ESS API** - Supporting service
7. **API** - Main NVCF API (bootstraps account and creates tokens)
8. **Invocation Service** - Function invocation
9. **gRPC Proxy** - Proxy service
10. **Notary Service** - Asset verification

## Default Namespaces

Each chart is deployed to a default namespace if not overridden:

| Chart | Default Namespace |
|-------|-------------------|
| Cassandra | `cassandra-system` |
| OpenBao | `vault-system` |
| NATS | `nats-system` |
| API Keys | `api-keys` |
| SIS | `sis` |
| ESS API | `ess` |
| API | `nvcf` |
| Invocation Service | `nvcf` |
| gRPC Proxy | `nvcf` |
| Notary Service | `nvcf` |

## Authentication

The task uses NGC credentials for:

- Pulling container images from NVCR
- Accessing Helm charts
- Bootstrapping registry credentials in the NVCF account

The `$oauthtoken` username is the standard NGC authentication mechanism.

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service  
- **Generic K8s** - Any Kubernetes cluster with sufficient resources

## Prerequisites

Before running this task:

1. A Kubernetes cluster must be deployed (use `deploy-k8s` task)
2. NGC credentials must be configured
3. Sufficient cluster resources for all services
4. Network connectivity to NGC registries

## Related Tasks

- `deploy-k8s` - Deploy the underlying Kubernetes cluster
- `destroy-nvcf-control-plane` - Clean up control plane components
- `get-kube-config` - Retrieve cluster credentials
- `deploy-infra` - Deploy infrastructure for the control plane
