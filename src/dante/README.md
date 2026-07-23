# Dante: Omniverse DevTech Analysis Toolkit for Engineers

Dante is a comprehensive tool designed to manage and automate workflows for deploying, testing, and maintaining the OVAS stack across cloud environments. It leverages a finite state machine-based workflow engine to execute multi-state operations efficiently and is platform-independent using Docker containers.

## Key Features

- **Workflow Management:** Define and execute workflows using simple YAML configuration files.
- **Modular Design:** Independent and loosely coupled states allow easy addition and removal of functionality.
- **Detailed Reporting:** Provides comprehensive logs and reports for every operation.
- **Extensible Utilities:** Includes generic, reusable clients for tools like `kubectl` and `helm`.
- **State Machine Engine:** Ensures precise execution order and dependency management for workflows.
- **Customizable Settings:** Supports environment-specific configurations through YAML variables.

## Design Overview

- **Main Module:** Entry point of the application, handling command-line arguments and initiating workflows or individual states.
- **Workflow Engine:** Core module implementing a finite state machine to manage the execution flow of workflows.
- **States:** Contains individual workflow states like `kas-deploy`, `log-collector`, and `network-test`. Each state adheres to a standard interface.
- **Pkg:** Provides utilities and clients for external tools like:
  - **Kubectl:** Manages `kubectl` operations.
  - **Helm:** Manages `Helm` chart operations.
  - **Utils:** Provides helpers for command execution and YAML configuration parsing.

## YAML Configuration

Workflows are defined using a YAML file that specifies the states and their settings. Each state represents a specific step in the workflow. Below is an example of `workflow-config.yaml`:

```yaml
states:
  kas-deploy:
    plugin: "microk8s"
  kas-destroy:
    plugin: "microk8s"

```

## Env var configuration

Workflows can be configured via environment variables as well. For example, you can configure the cluster name used by `deploy-k8s` by setting the env var: `DANTE_TASKS_DEPLOYK8S_EKS_CLUSTERNAME=dante-example`

### Explanation:
- **States:** Define the individual steps in the workflow.
- **Settings:** Specify configurations for each state. In this example, the `config` setting references an environment variable `OVAS_CONFIG`, which points to another YAML file like `microk8s.yaml`.
- **Flexibility:** States can have different or no settings depending on their requirements.

## How to Use Dante

### Commands

Dante provides the following commands:

#### Run an Entire Workflow

```bash
dante deploy --config workflow-config.yaml
```

This executes the complete workflow defined in `workflow-config.yaml`.

## How to add a new state (only for developers)

1. Implement your state logic in it's own .go file under the /states dir. See /states/prototype for an example.
2. Register its results type in the workflows.WorkflowResults type to enable other states to see the outputs of your new state.
3. Add your state to the workflow you're working with - for example, ./core/deploy.go, or in your custom workflow file.

## Contributing

Contributions to improve the tools container and deployment process are welcome. Please follow these steps:

1. Fork the repository.
2. Create a new branch for your feature or bug fix.
3. Commit your changes with descriptive messages.
4. Open a pull request for review.
