# Add NVCF Container Registries Task

## Overview

The `add-nvcf-container-registries` task adds container registry credentials to NVCF. It is idempotent: before adding each registry it lists existing credentials and skips any where both the `name` and `url` already match an existing entry.

## Configuration

The `add-nvcf-container-registries` task configuration is defined under the `tasks.add-nvcf-container-registries` section of your `dante.yaml` file.

```yaml
tasks:
  add-nvcf-container-registries:
    skip: false
    container_registries:
      - name: string
        url: string
        username: string
        password: string
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `container_registries` | list | `[]` | No | Container registries to add |
| `skip` | boolean | `false` | No | When set to `true`, the task is skipped |

### Container Registry Fields

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `name` | string | - | Yes | Name of the registry credential |
| `url` | string | - | Yes | Registry URL/hostname (for example `nvcr.io`) |
| `username` | string | - | Yes | Username for authenticating to the registry |
| `password` | string | - | Yes | Password or token for authenticating to the registry |

## Examples

### Add NGC Container Registry

```yaml
tasks:
  add-nvcf-container-registries:
    container_registries:
      - name: "ngc-container"
        url: "nvcr.io"
        username: "$oauthtoken"
        password: "nvapi-xxxxx"
```

### Add Multiple Registries

```yaml
tasks:
  add-nvcf-container-registries:
    container_registries:
      - name: "ngc-container"
        url: "nvcr.io"
        username: "$oauthtoken"
        password: "nvapi-xxxxx"
      - name: "dockerhub"
        url: "docker.io"
        username: "my-user"
        password: "my-token"
```

### Skip

```yaml
tasks:
  add-nvcf-container-registries:
    skip: true
```

## Output

The `add-nvcf-container-registries` task returns a `Result` object:

| Field | Type | Description |
|-------|------|-------------|
| `added_registries` | list | Registry URLs that were newly added |
| `existing_registries` | list | Registry URLs that were already present and skipped |

## Behavior

1. Lists all existing NVCF container registry credentials
2. For each configured registry, checks whether a credential with a matching **name and URL** already exists
3. Skips registries that already exist; adds those that do not

A registry is only skipped when both `name` and `url` match an existing credential. A credential with the same URL but a different name (or vice versa) will be added as a new entry.

## Related Tasks

- `destroy-nvcf-container-registries` - Removes container registry credentials from NVCF
