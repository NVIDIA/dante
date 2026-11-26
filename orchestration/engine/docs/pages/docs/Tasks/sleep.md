# Sleep Task

## Overview

The `sleep` task pauses workflow execution for a specified duration. This task is useful for waiting between deployment steps, allowing services to stabilize, or creating delays in testing scenarios.

## Configuration

The `sleep` task configuration is defined under the `tasks.sleep` section of your `dante.yaml` file.

```yaml
tasks:
  sleep:
    duration: duration
    skip: false
```

### Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `duration` | duration | - | Yes | The duration to sleep (e.g., `5m`, `30s`, `1h`, `2h30m`) |
| `skip` | boolean | `false` | No | When set to `true`, the task is skipped |

### Duration Format

The `duration` parameter accepts Go duration strings with the following units:

- `ns` - nanoseconds
- `us` or `µs` - microseconds
- `ms` - milliseconds
- `s` - seconds
- `m` - minutes
- `h` - hours

You can combine multiple units:
- `1h30m` - 1 hour and 30 minutes
- `2m30s` - 2 minutes and 30 seconds
- `500ms` - 500 milliseconds

## Prerequisites

None - this task has no external dependencies.

## Examples

### Sleep for 5 Minutes

```yaml
tasks:
  sleep:
    duration: "5m"
```

### Sleep for 30 Seconds

```yaml
tasks:
  sleep:
    duration: "30s"
```

### Sleep for 2 Hours

```yaml
tasks:
  sleep:
    duration: "2h"
```

### Complex Duration

```yaml
tasks:
  sleep:
    duration: "1h30m45s"
```

### Using in a Workflow

```yaml
tasks:
  deploy-lls:
    cluster_name: "my-cluster"
    helm:
      name: vm-operator
      version: 0.0.1
  
  sleep:
    duration: "5m"
  
  validate-system:
    expected_driver_version:
      - "550.*"

workflows:
  deploy:
    - name: deploy-k8s
    - name: deploy-lls
    - name: sleep  # Wait 5 minutes for LLS to stabilize
    - name: validate-system
```

### Skip Sleep

```yaml
tasks:
  sleep:
    duration: "5m"
    skip: true  # Task is skipped
```

### Environment Variable

You can set the duration via environment variable:

```yaml
tasks:
  sleep:
    duration: ""  # Set via environment variable
```

**Environment Variable:**
```bash
export DANTE_TASKS_SLEEP_DURATION="10m"
```

## Output

The `sleep` task returns an empty `Result` object. It does not produce any output or affect subsequent tasks beyond the time delay.

## Behavior

1. **Duration Validation**: If the duration is zero or negative, the task skips sleeping and logs a warning
2. **Sleep Execution**: The task sleeps for the specified duration, blocking workflow execution
3. **Logging**: The task logs when it starts sleeping and when sleep completes
4. **Skip Handling**: If `skip` is true, the task completes immediately without sleeping

## Use Cases

### Allow Service Initialization

Wait for a service to fully initialize before running tests:

```yaml
workflows:
  deploy:
    - name: deploy-nvcf-function
    - name: sleep  # Wait for services to start
    - name: validate-application
```

### Delay Between Operations

Add delays between operations to avoid rate limiting:

```yaml
workflows:
  deploy:
    - name: create-nvcf-function
    - name: sleep  # Wait before deploying
    - name: deploy-nvcf-function
```

### Testing Timeouts

Test timeout behavior by introducing delays:

```yaml
workflows:
  test:
    - name: start-service
    - name: sleep  # Wait to test reconnection
    - name: test-reconnection
```

### Stabilization Period

Allow cluster or infrastructure to stabilize:

```yaml
workflows:
  deploy:
    - name: deploy-k8s
    - name: sleep  # Wait for cluster to stabilize
    - name: deploy-nvcf-function
```

## Related Tasks

- `dummy` - A no-op task for testing workflows
- All tasks - Sleep can be used between any tasks in a workflow

## Troubleshooting

### Sleep Duration Too Long

If you accidentally configure a very long sleep duration:
- Interrupt the execution (Ctrl+C)
- Update the `duration` in your `dante.yaml`
- Re-run the workflow with `skip: true` to bypass the sleep

### Sleep Not Working

If the sleep task completes immediately:
- Check that `skip` is not set to `true`
- Verify the `duration` is positive and properly formatted
- Check the logs for warnings about zero or negative duration

### Workflow Timeout

If your workflow times out during sleep:
- Reduce the sleep duration
- Consider if the sleep is necessary
- Check if there are other ways to detect service readiness instead of sleeping

