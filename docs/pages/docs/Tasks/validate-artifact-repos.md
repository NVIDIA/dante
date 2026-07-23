# Validate Artifact Repos Task

## Overview

The `validate-artifact-repos` task is responsible for validating access to artifact repositories including Docker registries, Helm repositories, and container images. This task ensures that all required artifacts are accessible for deployment.

## Configuration

The `validate-artifact-repos` task configuration is defined under the `tasks.validate-artifact-repos` section of your `dante.yaml` file.

```yaml
tasks:
  validate-artifact-repos:
    skip: false                    # Optional: Skip this task entirely
    additional_registries:         # Additional registries to validate
      - "nvcr.io"
      - "ghcr.io"
    additional_images:             # Additional images to validate
      - registry: 0                # 0=NVCR, 1=GHCR, 2=DockerHub
        image: "nvidia/omniverse"
        tag: "latest"
        service: "applications"
      - registry: 1
        image: "user/custom-app"
        tag: "v1.0.0"
        service: "streaming"
    additional_helm_charts:        # Additional Helm charts to validate
      - "nvidia/omniverse"
      - "custom/chart"
```

## Common issues

- **Terraform Registry rate limiting (HTTP 429)**: When validating access to `https://www.terraform.io/`, the Terraform Registry may respond with a 429 status if too many requests originate from the same network (often the case on a shared VPN). In this case:
  - Try again later when rate limits reset.
  - If this validation is not required for your current workflow, you can skip the task by setting:

```yaml
tasks:
  validate-artifact-repos:
    skip: true
```

The task output will include a hint when a 429 is detected for the Terraform Registry.

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `additional_registries` | list | `[]` | No | Additional registries to validate |
| `additional_images` | list | `[]` | No | Additional Docker images to validate |
| `additional_helm_charts` | list | `[]` | No | Additional Helm charts to validate |

### Docker Image Configuration

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `registry` | integer | - | Yes | Registry type: 0=NVCR, 1=GHCR, 2=DockerHub |
| `image` | string | - | Yes | Docker image name |
| `tag` | string | - | Yes | Docker image tag |
| `service` | string | - | Yes | Service name for the image |

## Examples

### Basic Artifact Validation

```yaml
global:
  environment: eks

tasks:
  validate-artifact-repos:
    additional_registries:
      - "nvcr.io"
      - "ghcr.io"
```

### Custom Image Validation

```yaml
global:
  environment: aks

tasks:
  validate-artifact-repos:
    additional_images:
      - registry: 0  # NVCR
        image: "nvidia/omniverse"
        tag: "latest"
        service: "applications"
      - registry: 1  # GHCR
        image: "user/custom-app"
        tag: "v1.0.0"
        service: "streaming"
    additional_helm_charts:
      - "nvidia/omniverse"
      - "custom/chart"
```

### Skip Artifact Validation

```yaml
global:
  environment: noop

tasks:
  validate-artifact-repos:
    skip: true
```

## Output

The `validate-artifact-repos` task returns a `Result` object containing validation results:

**Validation Results**

- `RegistryCheckResults` - Map of registry validation results
- `ImageCheckResults` - Map of Docker image validation results
- `HelmCheckResults` - Map of Helm chart validation results

**Example Output:**
```yaml
Result:
  RegistryCheckResults:
    "nvcr.io": null  # null indicates success
    "ghcr.io": "authentication failed"
  ImageCheckResults:
    "nvidia/omniverse:latest": null
    "user/custom-app:v1.0.0": "image not found"
  HelmCheckResults:
    "nvidia/omniverse": null
    "custom/chart": "chart not found"
```

## Supported Registries

- **NVCR** (0) - NVIDIA Container Registry
- **GHCR** (1) - GitHub Container Registry
- **DockerHub** (2) - Docker Hub

## Supported Environments

- **EKS** - Amazon Elastic Kubernetes Service
- **AKS** - Azure Kubernetes Service
- **MicroK8s** - MicroK8s local cluster
- **Generic K8s** - Generic Kubernetes cluster

## Related Tasks

- `deploy-nvcf-function` - Application deployment
- `validate-system` - System validation
- `validate-k8s` - Kubernetes validation
- `deploy-infra` - Infrastructure deployment 