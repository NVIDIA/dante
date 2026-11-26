# Dummy Task

## Overview

The `dummy` task is a placeholder task designed for testing and development purposes. This task has no actual functionality and is primarily used for workflow testing, debugging, and as a template for creating new tasks.

## Configuration

The `dummy` task configuration is defined under the `tasks.dummy` section of your `dante.yaml` file.

```yaml
tasks:
  dummy:
    # No configuration parameters required
    # This task serves as a placeholder
```

### Global Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| No parameters | - | - | - | This task accepts no configuration parameters |

## How It Works

The `dummy` task is a minimal implementation that:

1. **No Operation**: Performs no actual work or validation
2. **Immediate Return**: Returns immediately with an empty result
3. **Testing Purpose**: Useful for testing workflow execution without side effects
4. **Development Template**: Can be used as a starting point for new task development

## Examples

### Basic Dummy Task Usage

```yaml
global:
  environment: eks

tasks:
  dummy:
    # No configuration needed
```

### Dummy Task in Workflow

```yaml
workflows:
  test:
    - name: dummy
  debug:
    - name: dummy
    - name: validate-system
```

## Output

The `dummy` task returns an empty `Result` object with no specific output values.

## Supported Environments

- **All Environments** - This task works in any environment as it performs no environment-specific operations

## Use Cases

### Testing and Development

- **Workflow Testing**: Test workflow execution without deploying actual resources
- **Debugging**: Use as a breakpoint in complex workflows
- **Development**: Template for creating new tasks

### Learning and Documentation

- **Examples**: Demonstrate basic task structure
- **Tutorials**: Use in learning workflows
- **Documentation**: Reference implementation for task development

## Related Tasks

- `validate-system` - System validation
- `validate-k8s` - Kubernetes validation
- Any other task for actual functionality

## Best Practices

1. **Development Only**: Use primarily for development and testing purposes
2. **Workflow Testing**: Include in test workflows to verify execution flow
3. **Template Usage**: Use as a starting point for new task development
4. **Documentation**: Reference when explaining task structure and workflow concepts

## Example Development Workflow

```yaml
workflows:
  develop:
    - name: dummy          # Start with dummy task
    - name: validate-system # Add actual functionality
    - name: dummy          # End with dummy task
```

This pattern allows developers to incrementally add functionality while maintaining a working workflow structure.
