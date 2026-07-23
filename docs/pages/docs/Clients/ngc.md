# NGC Client

## Overview

The `ngc` client is responsible for managing NVIDIA NGC (NVIDIA GPU Cloud) authentication and configuration. This client provides access to NGC services including container registries, model repositories, and NGC Cloud Functions.

## Configuration

The `ngc` client configuration is defined under the `ngc` section of your `dante.yaml` file.

```yaml
ngc:
  api_key: "nvapi-XXXXXXXX"        # NGC API Key
  org: "your-ngc-org"              # NGC Organization ID
  team: "your-ngc-team"            # NGC Team Name
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `api_key` | string | - | No | NGC API Key for authentication |
| `org` | string | - | No | NGC Organization ID |
| `team` | string | - | No | NGC Team name |

## Examples

### Basic NGC Configuration

```yaml
ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"
```

### Environment-Based Configuration

```yaml
ngc:
  org: "your-ngc-org"
  team: "your-ngc-team"
  # API key loaded from environment variable
```

### Multi-Organization Configuration

```yaml
ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "research-team"
```

## Environment Variables

The `ngc` client can be configured using NGC environment variables:

- `NGC_CLI_API_KEY` - NGC API Key
- `NGC_PERSONAL_API_KEY` - NGC Personal API Key (alternative)
- `NGC_ORG` - NGC Organization ID
- `NGC_TEAM` - NGC Team name

## Authentication Methods

The `ngc` client supports multiple authentication methods:

1. **API Key** - Use NGC API Key for authentication
2. **Environment Variables** - Use NGC environment variables
3. **NGC CLI** - Use NGC CLI authentication

## NGC API Key Generation

To generate an NGC API Key:

1. Go to [https://org.ngc.nvidia.com/setup](https://org.ngc.nvidia.com/setup)
2. Sign in to your NGC account
3. Navigate to the API Keys section
4. Generate a new API Key
5. Copy the key and use it in your configuration

## Usage

The `ngc` client is used by tasks that require NGC services:

- **deploy-infra** - NVCF function deployment
- **deploy-nvcf-function** - NGC container image deployment
- **validate-artifact-repos** - NGC registry validation
- **validate-application** - NGC application validation

## Supported NGC Services

- **NVCF** - NVIDIA Cloud Functions
- **NGC Container Registry** - NGC container images
- **NGC Model Registry** - NGC model repositories
- **NGC Helm Charts** - NGC Helm chart repositories

## Related Tasks

- `deploy-infra` - NVCF infrastructure deployment
- `deploy-nvcf-function` - NGC application deployment
- `validate-artifact-repos` - NGC registry validation
- `validate-application` - NGC application validation 
