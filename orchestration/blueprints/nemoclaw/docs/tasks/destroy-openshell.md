# Destroy OpenShell

## Overview

The `destroy-openshell` task removes the OpenShell binaries installed by `deploy-openshell` from the NemoClaw host.

This task is intentionally narrow. It does not delete NemoClaw state, OpenShell sandboxes, OpenShell gateway containers, or Docker artifacts. Run `destroy-nemoclaw` before this task when you want to remove the NemoClaw installation and sandbox.

The task streams remote stdout/stderr into Dante's live task logs while preserving cleanup metrics for the Visualizer stats view.

## Configuration

```yaml
tasks:
  destroy-nemoclaw:
    sandbox_name: "nemoclaw"

  destroy-openshell:
    remove_user_binary: true
    remove_system_binary: true
    remove_root_binary: true

workflows:
  destroy:
    - name: destroy-nemoclaw
    - name: destroy-openshell
```

When `ssh.ip_address` is set at the top level and the SSH user is set by either `ssh.user` or `SSH_USER`, you do not need to set `tasks.destroy-openshell.hostname` or `tasks.destroy-openshell.user`.

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, skip the task |
| `hostname` | string | `""` | No | Optional task-level override for the NemoClaw host. If omitted, the task falls back to `ssh.ip_address` |
| `user` | string | `""` | No | Optional task-level override for the SSH username. If omitted, the task falls back to `ssh.user` |
| `sudo_password` | string | `""` | No | Optional password used for `sudo`. If omitted, the task falls back to `ssh.password` |
| `state_dir` | string | `"~/.dante/nemoclaw"` | No | Remote directory used for OpenShell cleanup metrics |
| `remove_user_binary` | boolean | `true` | No | If true, remove `~/.local/bin/openshell` for the SSH user |
| `remove_system_binary` | boolean | `true` | No | If true, remove `/usr/local/bin/openshell` |
| `remove_root_binary` | boolean | `true` | No | If true, remove `/root/.local/bin/openshell` |

## Results

| Result | Type | Description |
|--------|------|-------------|
| `hostname` | string | Hostname or IP used for SSH |
| `user` | string | SSH user used for cleanup |
| `removed_user_binary` | boolean | Whether the user-local binary was removed |
| `removed_system_binary` | boolean | Whether the system binary was removed |
| `removed_root_binary` | boolean | Whether the root-local binary was removed |
| `metrics` | string | Remote metrics JSON path |

## Run

```bash
DANTE_GLOBAL_BLOCKONEXIT=never \
go run . execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --task destroy-openshell
```

## Related Tasks

- `deploy-openshell` - Installs OpenShell binaries
- `destroy-nemoclaw` - Removes the NemoClaw installation and sandbox before OpenShell cleanup
