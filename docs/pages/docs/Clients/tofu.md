# Tofu Client

## Overview

The `tofu` client is responsible for managing Terraform infrastructure deployments. This client provides configuration for Terraform binary path, infrastructure-as-code directory, and state file management, including local and remote backends.

## Configuration

The `tofu` client configuration is defined under the `tofu` section of your `dante.yaml` file.

```yaml
tofu:
  binary_path: "terraform"         # Path to Terraform binary
  iac_directory: "/iac"            # Infrastructure-as-code directory
  state_file: "terraform.tfstate"  # Terraform state file path
  backend:                         # Optional remote backend configuration
    strategy: ""                   # "", "file", "http", or "s3"
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `binary_path` | string | `"terraform"` | No | Path to the Terraform binary executable |
| `iac_directory` | string | `"/iac"` | No | Directory containing Terraform infrastructure-as-code files. Relative paths resolve from the workspace `dante.yaml` location. If the configured directory is missing, Dante falls back to a bundled `iac` directory containing the requested module, such as `/iac` in the Docker image or the repo-level `iac` directory during local development |
| `state_file` | string | `"terraform.tfstate"` | No | Path to the Terraform state file |
| `backend.strategy` | string | `""` | No | Backend strategy: `file`, `http`, `s3`, or empty (`""`, which defaults to local file behavior) |
| `backend.file.path` | string | `"terraform.tfstate"` | No | Local state file path when `backend.strategy: "file"` |
| `backend.http.address` | string | - | Yes (for `http`) | HTTP backend address |
| `backend.http.username` | string | `""` | No | HTTP backend username |
| `backend.http.password` | string | `""` | No | HTTP backend password |
| `backend.s3.bucket` | string | - | Yes (for `s3`) | S3 bucket name for remote state |
| `backend.s3.key` | string | - | Yes (for `s3`) | S3 object key for the state file |
| `backend.s3.region` | string | - | Yes (for `s3`) | AWS region of the S3 bucket |

## Examples

### Basic Tofu Configuration

```yaml
tofu:
  binary_path: "/usr/local/bin/terraform"
  iac_directory: "./terraform"
  state_file: "./terraform.tfstate"
```

### Custom Infrastructure Directory

```yaml
tofu:
  binary_path: "terraform"
  iac_directory: "./infrastructure/aws"
  state_file: "./infrastructure/aws/terraform.tfstate"
```

### HTTP Remote State Configuration

```yaml
tofu:
  backend:
    strategy: "http"
    http:
      address: "https://state.example.com/terraform/my-state"
      username: "state-user"
      password: "${TOFU_STATE_PASSWORD}"
```

### S3 Remote State Configuration

```yaml
tofu:
  backend:
    strategy: "s3"
    s3:
      bucket: "dante-ci-tofu-state"
      key: "workspaces/my-workspace/terraform.tfstate"
      region: "us-west-2"
```

## Usage

The `tofu` client is used by tasks that require Terraform operations:

- **deploy-infra** - Infrastructure deployment using Terraform
- **deploy-k8s** - Kubernetes cluster deployment
- **remove-infra** - Infrastructure cleanup
- **destroy-k8s** - Kubernetes cluster destruction

## Environment Variables

The `tofu` client can also be configured using environment variables:

- `DANTE_TOFU_BINARYPATH` - Override the Terraform binary path
- `DANTE_TOFU_IACDIRECTORY` - Override the infrastructure-as-code directory
- `DANTE_TOFU_STATEFILE` - Override the state file path
- `TF_HTTP_ADDRESS` / `TF_HTTP_USERNAME` / `TF_HTTP_PASSWORD` - HTTP backend aliases
- `TF_S3_BUCKET` / `TF_S3_KEY` / `TF_S3_REGION` - S3 backend aliases

## Related Tasks

- `deploy-infra` - Infrastructure deployment
- `deploy-k8s` - Kubernetes cluster deployment
- `remove-infra` - Infrastructure cleanup
- `destroy-k8s` - Kubernetes cluster destruction
