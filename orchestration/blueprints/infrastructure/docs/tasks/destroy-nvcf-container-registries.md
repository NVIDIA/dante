# Destroy NVCF Container Registries Task

## Overview

The `destroy-nvcf-container-registries` task removes container registries from NVCF and verifies they are no longer present after cleanup.

This task follows a simple audit-and-clean flow:
- List and print existing container registries
- Remove requested container registries if present
- List and print container registries again
- Verify requested registries are absent

## Configuration

The `destroy-nvcf-container-registries` task configuration is defined under the `tasks.destroy-nvcf-container-registries` section of your `dante.yaml` file.

```yaml
tasks:
  destroy-nvcf-container-registries:
    container_registries:
      - name: string
        url: string
    skip: false
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `container_registries` | list | `[]` | No | Container registries to ensure are absent |
| `skip` | boolean | `false` | No | When set to `true`, the task is skipped |

### Container Registry Fields

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `name` | string | - | Yes | Name of the registry credential to remove |
| `url` | string | - | Yes | Registry URL/hostname to remove (for example `nvcr.io`) |

## Examples

### Remove NGC Container Registry

```yaml
tasks:
  destroy-nvcf-container-registries:
    container_registries:
      - name: "ngc-container"
        url: "nvcr.io"
```

### Remove Multiple Container Registries

```yaml
tasks:
  destroy-nvcf-container-registries:
    container_registries:
      - name: "ngc-container"
        url: "https://nvcr.io"
      - name: "dockerhub"
        url: "docker.io"
```

### Skip Container Registry Cleanup

```yaml
tasks:
  destroy-nvcf-container-registries:
    skip: true
```

## Output

The `destroy-nvcf-container-registries` task returns a `Result` object:

| Field | Type | Description |
|-------|------|-------------|
| `removed_registries` | list | Registry URLs that were removed |
| `missing_registries` | list | Registry URLs that were already absent |

## Behavior

1. Lists current NVCF container registries and prints them to logs
2. For each configured registry, deletes it only if a credential with a matching **name and URL** exists
3. Lists registries again and prints the post-cleanup state
4. Fails if any configured registry is still present after cleanup

A registry is considered absent if no existing credential matches both `name` and `url`. A credential with the same URL but a different name (or vice versa) will not be touched.

## Related Tasks

- `add-nvcf-container-registries` - Adds container registries to NVCF
- `destroy-nvcf-function` - Removes NVCF functions
