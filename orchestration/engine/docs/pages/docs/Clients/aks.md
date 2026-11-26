# AKS Client

## Overview

The `aks` client is responsible for managing Azure Kubernetes Service (AKS) authentication and configuration. This client provides access to Azure services including AKS clusters, Azure Container Registry, and other Azure resources.

## Configuration

The `aks` client configuration is defined under the `aks` section of your `dante.yaml` file.

```yaml
aks:
  tenant_id: "00000000-0000-0000-0000-000000000000"      # Azure Tenant ID
  subscription_id: "00000000-0000-0000-0000-000000000000"  # Azure Subscription ID
  location: "eastus"                                      # Azure Location
  resource_group_name: "my-resource-group"                # Azure Resource Group
  client_id: "00000000-0000-0000-0000-000000000000"      # Azure Client ID
  client_secret: "your-client-secret"                     # Azure Client Secret
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `tenant_id` | string | - | No | Azure Tenant ID for authentication |
| `subscription_id` | string | - | No | Azure Subscription ID for resource management |
| `location` | string | - | No | Azure region/location for resource deployment |
| `resource_group_name` | string | - | No | Azure Resource Group name |
| `client_id` | string | - | No | Azure Client ID (Service Principal) |
| `client_secret` | string | - | No | Azure Client Secret (Service Principal) |

For containerized runs, prefer the same provider-config-store pattern used by
the AWS client where possible: mount the host Azure config directory into the
Dante container, for example `$HOME/.azure` to `/root/.azure`, and keep
workflow YAML limited to non-secret selectors such as subscription, tenant,
location, and resource group. The current AKS client still supports explicit
service-principal fields and Azure environment variables for existing
workflows; future Azure provider work should avoid adding new workspace-local
credential files.

## Examples

### Basic AKS Configuration

```yaml
aks:
  tenant_id: "00000000-0000-0000-0000-000000000000"
  subscription_id: "00000000-0000-0000-0000-000000000000"
  location: "eastus"
  resource_group_name: "my-resource-group"
  client_id: "00000000-0000-0000-0000-000000000000"
  client_secret: "your-client-secret"
```

### Environment-Based Configuration

```yaml
aks:
  location: "westus2"
  resource_group_name: "my-resource-group"
  # Other credentials loaded from environment variables
```

### Multi-Region Configuration

```yaml
aks:
  tenant_id: "00000000-0000-0000-0000-000000000000"
  subscription_id: "00000000-0000-0000-0000-000000000000"
  location: "eastus"
  resource_group_name: "my-resource-group"
  client_id: "00000000-0000-0000-0000-000000000000"
  client_secret: "your-client-secret"
```

## Environment Variables

The `aks` client can be configured using Azure environment variables:

- `AZURE_TENANT_ID` - Azure Tenant ID
- `AZURE_SUBSCRIPTION_ID` - Azure Subscription ID
- `AZURE_LOCATION` - Azure region/location
- `AZURE_RESOURCE_GROUP` - Azure Resource Group name
- `AZURE_CLIENT_ID` - Azure Client ID (Service Principal)
- `AZURE_CLIENT_SECRET` - Azure Client Secret (Service Principal)

## Authentication Methods

The `aks` client supports multiple authentication methods:

1. **Service Principal** - Use Azure Service Principal credentials
2. **Environment Variables** - Use Azure environment variables
3. **Azure CLI** - Use Azure CLI authentication
4. **Managed Identity** - Use Azure Managed Identity when running on Azure

## Usage

The `aks` client is used by tasks that require Azure services:

- **deploy-infra** - Azure infrastructure deployment
- **deploy-k8s** - AKS cluster deployment
- **quota-check** - Azure resource quota validation
- **remove-infra** - Azure resource cleanup
- **destroy-k8s** - AKS cluster destruction

## Supported Azure Services

- **AKS** - Azure Kubernetes Service
- **ACR** - Azure Container Registry
- **Key Vault** - Azure Key Vault
- **Application Gateway** - Azure Application Gateway
- **Load Balancer** - Azure Load Balancer
- **DNS** - Azure DNS

## Related Tasks

- `deploy-infra` - Infrastructure deployment
- `deploy-k8s` - AKS cluster deployment
- `quota-check` - Resource quota validation
- `remove-infra` - Infrastructure cleanup
- `destroy-k8s` - AKS cluster destruction
