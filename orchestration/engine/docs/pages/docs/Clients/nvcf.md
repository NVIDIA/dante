# NVCF Client

## Overview

The `nvcf` client provides direct integration with NVIDIA Cloud Functions (NVCF) APIs. This client handles communication with NVCF control planes, manages function lifecycles, and supports both NGC-based and direct API access patterns.

## Configuration

The `nvcf` client configuration is defined under the `nvcf` section of your `dante.yaml` file.

```yaml
nvcf:
  mode: "ngc"                           # Mode: "ngc" or "direct"
  admin_token: "admin-token-here"       # Admin token for self-hosted control planes
  nca_id: "nvcf-default"                # NCA ID for direct API calls
  grpc_endpoint:
    scheme: "https://"
    host: "grpc.nvcf.nvidia.com"
    port: 443
  api_endpoint:
    scheme: "https://"
    host: "api.nvcf.nvidia.com"
    port: 443
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `mode` | string | `"ngc"` | No | API mode: `"ngc"` (via NGC) or `"direct"` (direct to NVCF) |
| `admin_token` | string | - | No | Admin token for self-hosted NVCF control planes |
| `nca_id` | string | `"nvcf-default"` | No | NCA ID for direct NVCF API calls |
| `grpc_endpoint` | object | See below | No | gRPC endpoint configuration |
| `api_endpoint` | object | See below | No | API endpoint configuration |

### gRPC Endpoint Configuration

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `scheme` | string | `"https://"` | URL scheme for gRPC traffic |
| `host` | string | `"grpc.nvcf.nvidia.com"` | gRPC endpoint hostname |
| `port` | uint16 | `443` | gRPC endpoint port |

### API Endpoint Configuration

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `scheme` | string | `"https://"` | URL scheme for API traffic |
| `host` | string | `"api.nvcf.nvidia.com"` | API endpoint hostname |
| `port` | uint16 | `443` | API endpoint port |

## Modes

### NGC Mode

In NGC mode (`mode: "ngc"`), the NVCF client makes API calls through NGC's routing layer. This is the default and recommended mode for production use.

```yaml
nvcf:
  mode: "ngc"

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"
```

**Features:**
- Uses NGC authentication and authorization
- Routes through NGC's API gateway
- Supports organization and team-based access control
- Production-grade reliability and monitoring

### Direct Mode

In direct mode (`mode: "direct"`), the NVCF client communicates directly with the NVCF control plane API. This mode is useful for testing pre-production NVCF deployments or self-hosted control planes.

```yaml
nvcf:
  mode: "direct"
  admin_token: "your-admin-token"
  nca_id: "your-nca-id"
```

**Features:**
- Direct API access to NVCF control plane
- Bypasses NGC routing layer
- Requires admin token for authentication
- Useful for testing and development

## Examples

### Basic NGC Mode Configuration

```yaml
nvcf:
  mode: "ngc"

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"
```

### Direct Mode with Self-Hosted Control Plane

```yaml
nvcf:
  mode: "direct"
  admin_token: "admin-token-here"
  nca_id: "my-nca-cluster"
  api_endpoint:
    scheme: "https://"
    host: "nvcf-control-plane.example.com"
    port: 443
```

### Custom Endpoints

For testing against a local or custom NVCF deployment:

```yaml
nvcf:
  mode: "direct"
  admin_token: "test-token"
  nca_id: "local-dev"
  api_endpoint:
    scheme: "http://"
    host: "localhost"
    port: 8080
  grpc_endpoint:
    scheme: "http://"
    host: "localhost"
    port: 9090
```

### Environment-Based Configuration

The NVCF client can be configured using environment variables:

```yaml
nvcf:
  mode: "ngc"
  # Other values loaded from environment variables
```

With environment variables:
```bash
export DANTE_MODE="direct"
export DANTE_ADMIN_TOKEN="admin-token"
export DANTE_NCA_ID="my-cluster"
export DANTE_API_ENDPOINT_HOST="api.nvcf.example.com"
export DANTE_API_ENDPOINT_PORT="443"
```

## Environment Variables

The `nvcf` client can be configured using environment variables with the `DANTE_` prefix:

- `DANTE_MODE` - API mode (`ngc` or `direct`)
- `DANTE_ADMIN_TOKEN` or `NVCF_ADMIN_TOKEN` - Admin token
- `DANTE_NCA_ID` or `NVCF_NCA_ID` - NCA ID
- `DANTE_GRPC_ENDPOINT_SCHEME` - gRPC scheme
- `DANTE_GRPC_ENDPOINT_HOST` - gRPC hostname
- `DANTE_GRPC_ENDPOINT_PORT` - gRPC port
- `DANTE_API_ENDPOINT_SCHEME` - API scheme
- `DANTE_API_ENDPOINT_HOST` - API hostname
- `DANTE_API_ENDPOINT_PORT` - API port

## Authentication

### NGC Mode Authentication

When using NGC mode, authentication is handled through the [NGC client](ngc.md) configuration. You must provide:
- NGC API Key
- Organization ID
- Team name (optional)

### Direct Mode Authentication

When using direct mode, authentication requires:
- Admin token for the NVCF control plane
- NCA ID for the target cluster

## Usage

The `nvcf` client is used by NVCF-related tasks:

- **create-nvcf-function** - Creates NVCF streaming functions
- **deploy-nvcf-function** - Deploys and manages NVCF functions
- **destroy-nvcf-function** - Removes NVCF functions
- **validate-nvcf-cluster** - Validates NVCF cluster configuration

## NVCF Operations

The NVCF client supports the following operations:

### Function Management
- Create functions with streaming capabilities
- List all functions in an organization
- Delete functions and versions
- Deploy functions to clusters

### Deployment Management
- Deploy functions with specific GPU types
- Configure instance counts (min/max)
- Target specific clusters
- Wait for deployment readiness

### Cluster Management
- Create NVCF clusters
- Get cluster information
- List available clusters
- Rotate cluster service keys
- Get cluster GPU usage statistics

### Organization Management
- Retrieve organization information
- Get NCA IDs for organizations

## Related Configuration

The NVCF client works in conjunction with:

- **[NGC Client](ngc.md)** - Required for NGC mode authentication
- **[Streamer Client](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/ovonsm/docs/clients/streamer.md)** - For connecting to NVCF streaming applications
- **[Proxy Configuration](../Using%20Dante/engine-workflow-reference.md#proxy)** - For local proxy support

## Related Tasks

- [`create-nvcf-function`](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/docs/tasks/create-nvcf-function.md) - Create NVCF functions
- [`deploy-nvcf-function`](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/docs/tasks/deploy-nvcf-function.md) - Deploy NVCF functions
- [`destroy-nvcf-function`](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/docs/tasks/destroy-nvcf-function.md) - Remove NVCF functions
- [`validate-nvcf-cluster`](https://github.com/NVIDIA/dante/blob/main/orchestration/blueprints/infrastructure/docs/examples/validate-nvcf-cluster.md) - Validate clusters

## Troubleshooting

### Connection Issues

If you're experiencing connection issues:

1. **Verify endpoint configuration** - Ensure the API and gRPC endpoints are correct
2. **Check authentication** - Verify your NGC API key or admin token is valid
3. **Confirm mode setting** - Ensure `mode` is set correctly (`ngc` or `direct`)
4. **Test network connectivity** - Ensure you can reach the NVCF endpoints

### Authentication Errors

For authentication errors:

1. **NGC Mode**: Verify your NGC API key is valid and has proper permissions
2. **Direct Mode**: Ensure your admin token is current and has necessary privileges
3. **Organization Access**: Confirm you have access to the specified organization/team

### Custom Endpoints

When using custom endpoints:

1. Ensure the scheme matches your deployment (http:// for local, https:// for production)
2. Verify ports are accessible and not blocked by firewalls
3. Check that the NVCF control plane is running and accessible
4. Confirm your NCA ID matches the deployed cluster

## Best Practices

1. **Use NGC Mode for Production** - NGC mode provides better reliability and monitoring
2. **Secure Admin Tokens** - Store admin tokens securely, use environment variables
3. **Test with Direct Mode** - Use direct mode for testing pre-production deployments
4. **Configure Timeouts** - Set appropriate timeouts for long-running operations
5. **Monitor Deployments** - Use wait operations to ensure deployments complete successfully
