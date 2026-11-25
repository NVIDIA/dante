# Destroy NVCF Function Task

## Overview

The `destroy-nvcf-function` task is responsible for deleting NVIDIA Cloud Functions (NVCF) and cleaning up their deployments. This task provides an idempotent way to remove functions by ID/version or by function name.

## Configuration

The `destroy-nvcf-function` task configuration is defined under the `tasks.destroy-nvcf-function` section of your `dante.yaml` file.

```yaml
tasks:
  destroy-nvcf-function:
    function_id: string
    version_id: string
    function_name: string
    skip: false
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `function_id` | string | - | No | The ID of the NVCF function to delete. If not provided, will be taken from `create-nvcf-function` task results |
| `version_id` | string | - | No | The version of the function to delete. If not provided, will be taken from `create-nvcf-function` task results |
| `function_name` | string | - | No | The name of the function to delete (alternative to function_id). Will search for function by name and delete all matching versions |
| `destroy_all` | boolean | `false` | No | If true, destroys all NVCF functions visible to the client. |
| `skip` | boolean | `false` | No | When set to `true`, the task is skipped |

## Prerequisites

- **NGC API Key**: Required for NVCF API access
- **NGC Organization**: Required for function deletion

## Examples

### Delete Function by Name

The simplest approach is to delete by function name:

```yaml
global:
  environment: nvcf

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"

tasks:
  destroy-nvcf-function:
    function_name: "my-function"
```

### Delete Function Using Task Results

When following a `create-nvcf-function` task, the function ID and version are automatically retrieved:

```yaml
tasks:
  create-nvcf-function:
    streaming_function_name: "my-function"
    streaming_container_image: "nvcr.io/my-org/my-image:latest"
  
  destroy-nvcf-function: {}  # Automatically uses function ID from create-nvcf-function

workflows:
  destroy:
    - name: destroy-nvcf-function
```

### Delete Function by ID and Version

```yaml
tasks:
  destroy-nvcf-function:
    function_id: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
    version_id: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
```

### Using Environment Variables

```yaml
tasks:
  destroy-nvcf-function:
    function_name: ""  # Set via environment variable

workflows:
  destroy:
    - name: destroy-nvcf-function
```

**Environment Variable:**
```bash
export DANTE_TASKS_DESTROYNVCFFUNCTION_FUNCTIONNAME="my-function-${RUN_ID}"
```

### Skip Destruction

```yaml
tasks:
  destroy-nvcf-function:
    skip: true
```

### Destroy All Functions

To delete ALL functions visible to your API key/Org:

```yaml
tasks:
  destroy-nvcf-function:
    destroy_all: true
```

## Output

The `destroy-nvcf-function` task returns an empty `Result` object. The task succeeds if the function is deleted or if it doesn't exist (idempotent behavior).

## Behavior

1. **Function Resolution**: The task determines which function to delete using the following priority:
   - Explicit `function_id` and `version_id` parameters
   - Function ID and version from `create-nvcf-function` task results
   - Function name lookup via `function_name` parameter

2. **Deletion by ID**: If both function ID and version ID are available, the task deletes the specific function version

3. **Deletion by Name**: If only function name is provided, the task:
   - Lists all functions in the organization
   - Finds functions matching the specified name
   - Deletes all matching versions

4. **Idempotent**: The task is idempotent - it succeeds even if the function doesn't exist:
   - If deleting by ID and the function is not found, the task succeeds
   - If deleting by name and no functions match, the task succeeds
   - This allows safe re-execution without errors

5. **Error Handling**: Only actual API errors (not "not found" errors) cause the task to fail

## Related Tasks

- `create-nvcf-function` - Creates NVCF functions
- `deploy-nvcf-function` - Deploys NVCF functions
- `remove-infra` - Legacy task that delegates to this task for NVCF cleanup (deprecated)

## Migration from remove-infra

If you are currently using `remove-infra` with NVCF configuration, migrate to this task:

**Before:**
```yaml
global:
  environment: nvcf

tasks:
  setup-infra:
    nvcf:
      streaming_function_name: "my-function"
      streaming_container_image: "nvcr.io/my-org/my-image:latest"

workflows:
  destroy:
    - name: remove-infra
```

**After:**
```yaml
tasks:
  create-nvcf-function:
    streaming_function_name: "my-function"
    streaming_container_image: "nvcr.io/my-org/my-image:latest"
  
  destroy-nvcf-function:
    function_name: "my-function"

workflows:
  deploy:
    - name: create-nvcf-function
    - name: deploy-nvcf-function
  
  destroy:
    - name: destroy-nvcf-function
```

## Complete Workflow Example

```yaml
global:
  environment: nvcf

ngc:
  api_key: "nvapi-XXXXXXXX"
  org: "your-ngc-org"
  team: "your-ngc-team"

tasks:
  create-nvcf-function:
    streaming_function_name: "my-function"
    streaming_container_image: "nvcr.io/my-org/my-image:latest"
  
  deploy-nvcf-function:
    deployment_specification:
        instance_type: "DGX-CLOUD.GPU.L40_1x"
        gpu: "L40"
        min_instances: "1"
        max_instances: "1"
  
  destroy-nvcf-function:
    function_name: "my-function"

workflows:
  deploy:
    - name: create-nvcf-function
    - name: deploy-nvcf-function
  
  destroy:
    - name: destroy-nvcf-function
```

## Troubleshooting

### Function Not Found

This is not an error - the task is idempotent and succeeds if the function doesn't exist. This message appears as:
```
OK: Function <name> does not exist (already deleted or never created)
```

### Multiple Functions with Same Name

If you have multiple functions with the same name and delete by name, all matching versions will be deleted. To delete specific versions:
- Use `function_id` and `version_id` parameters instead
- Ensure function names are unique in your organization

### Permission Denied

If you see permission errors:
- Verify your NGC API key has permission to delete functions
- Check that you're using the correct NGC organization
- Ensure the function belongs to your organization
