# AWS Client

## Overview

The `aws` client is responsible for managing AWS cloud provider authentication and configuration. This client provides access to AWS services including EKS, EC2, and other AWS resources.

## Configuration

The `aws` client configuration is defined under the `aws` section of your `dante.yaml` file.

```yaml
aws:
  region: "us-west-2"
  profile: "default"
  sdk_load_config: true
  shared_config_file: "/root/.aws/config"
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `access_key_id` | string | - | No | AWS Access Key ID for authentication |
| `secret_access_key` | string | - | No | AWS Secret Access Key for authentication |
| `session_token` | string | - | No | AWS Session Token for temporary credentials |
| `region` | string | `"us-west-2"` | No | AWS region for resource deployment |
| `profile` | string | - | No | AWS shared config profile used by SDK, AWS CLI, and OpenTofu subprocesses |
| `shared_config_file` | string | - | No | Optional path to the mounted AWS shared config file, such as `/root/.aws/config` |
| `shared_credentials_file` | string | - | No | Optional path to the mounted AWS shared credentials file, such as `/root/.aws/credentials` |
| `sdk_load_config` | boolean | `false` | No | If true, sets `AWS_SDK_LOAD_CONFIG=1` for AWS SDK and Terraform/OpenTofu subprocesses |
| `allow_env_credentials` | boolean | `false` | No | If true, suppresses suggestions that credentials should be set in the Dante workflow file |

## Examples

### Shared Config Profile

```yaml
aws:
  region: "us-west-2"
  profile: "default"
  sdk_load_config: true
  shared_config_file: "/root/.aws/config"
```

For containerized runs, mount the host AWS directory into the Dante container.
Mounting the whole directory keeps `config`, optional `credentials`, AWS SSO
cache, and AWS CLI cache files visible to Terraform/OpenTofu, the AWS CLI, and
the SDK:

```bash
docker run --rm \
  -v "$HOME/.aws:/root/.aws:ro" \
  -v "$HOME/nemoclaw_workspace_csp:/workspace" \
  dante-local-run \
  execute --workspace /workspace --config dante-ollama-nemoclaw.yaml --workflow deploy-nemoclaw-with-ollama
```

The selected profile in `$HOME/.aws/config` can use static credentials, SSO, or `credential_process`.

This is the provider-config-store pattern Dante should use for cloud access:
workflow YAML carries selectors such as profile, region, project, or
subscription, while credentials stay in the provider's normal host-side config
store or CI-generated config directory. Future GCP and Azure provider clients should
follow the same shape by mounting `$HOME/.config/gcloud` or `$HOME/.azure` and
passing only non-secret selectors through `dante.yaml`.

### Temporary Credentials

```yaml
aws:
  access_key_id: "ASIAIOSFODNN7EXAMPLE"
  secret_access_key: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
  session_token: "AQoEXAMPLEH4aoAH0gNCAPyJxz4BlCFFxWNE1OPTgk5..."
  region: "us-east-1"
```

### Static Credentials

```yaml
aws:
  access_key_id: "AKIAIOSFODNN7EXAMPLE"
  secret_access_key: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
  region: "us-west-2"
```

## Environment Variables

The `aws` client can be configured using standard AWS environment variables:

- `AWS_ACCESS_KEY_ID` - AWS Access Key ID
- `AWS_SECRET_ACCESS_KEY` - AWS Secret Access Key
- `AWS_SESSION_TOKEN` - AWS Session Token for temporary credentials
- `AWS_REGION` - AWS region (defaults to `us-west-2`)
- `AWS_DEFAULT_REGION` - AWS default region
- `AWS_PROFILE` - AWS shared config profile
- `AWS_CONFIG_FILE` - AWS shared config file path
- `AWS_SHARED_CREDENTIALS_FILE` - AWS shared credentials file path
- `AWS_SDK_LOAD_CONFIG` - enables shared config loading for SDKs that require it

## Authentication Methods

The `aws` client supports multiple authentication methods:

1. **AWS Profiles** - Configure `aws.profile` and mount the AWS shared config file
2. **Explicit Credentials** - Configure access keys directly in the YAML file
3. **Environment Variables** - Use AWS environment variables
4. **IAM Roles** - Use IAM roles when running on AWS infrastructure

## Usage

The `aws` client is used by tasks that require AWS services:

- **deploy-infra** - EC2 instance deployment
- **deploy-k8s** - EKS cluster deployment
- **quota-check** - AWS resource quota validation
- **remove-infra** - AWS resource cleanup
- **destroy-k8s** - EKS cluster destruction

## Supported AWS Services

- **EKS** - Amazon Elastic Kubernetes Service
- **EC2** - Amazon Elastic Compute Cloud
- **IAM** - Identity and Access Management
- **S3** - Simple Storage Service
- **ACM** - AWS Certificate Manager
- **Route53** - Domain Name System

## Related Tasks

- `deploy-infra` - Infrastructure deployment
- `deploy-k8s` - EKS cluster deployment
- `quota-check` - Resource quota validation
- `remove-infra` - Infrastructure cleanup
- `destroy-k8s` - EKS cluster destruction
