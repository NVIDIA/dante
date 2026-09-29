# Destroy NemoHermes

## Overview

The `destroy-nemohermes` task cleans up a NemoHermes deployment on an SSH-reachable host.

Use this task in workflows where `deploy-nemohermes` replaced `deploy-nemoclaw`. The task inherits host, SSH user, state directory, sandbox name, and deployment name from a preceding `deploy-nemohermes` result when available. It can also fall back to a preceding `deploy-nemoclaw` result for compatibility with older workflows.

By default, the task reuses the `destroy-nemoclaw` cleanup flow because NemoHermes is installed as the Hermes agent variant of NemoClaw. If the target uses a different cleanup command, set `destroy_command`; custom commands do not require the `nemoclaw` CLI to be present first.

Normal cleanup preserves reusable images and downloads, following the [NemoClaw cache lifecycle](destroy-nemoclaw.md#cache-lifecycle). Generated Spark configs also include explicit `purge-nemohermes-with-*` and `purge-nemohermes-all` workflows.

## Configuration

```yaml
tasks:
  destroy-nemohermes:
    deployment_name: "nemohermes"

  destroy-nemoclaw:
    sandbox_name: "nemoclaw"

workflows:
  destroy-nemohermes-with-ollama: archive-nemoclaw-run, destroy-ollama, destroy-nemohermes
```

Custom command example:

```yaml
tasks:
  destroy-nemohermes:
    sandbox_name: "nemoclaw"
    deployment_name: "nemohermes"
    destroy_command: "nemohermes sandbox destroy \"$SANDBOX_NAME\" --yes"
```

The custom command runs on the remote host and can reference `SANDBOX_NAME`, `NEMOHERMES_DEPLOYMENT_NAME`, and `STATE_DIR`.

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, skip the task |
| `hostname` | string | `""` | No | Optional task-level override for the NemoClaw host. If omitted, the task falls back to `ssh.ip_address`, `provision-nemoclaw-vm`, `deploy-nemohermes`, or `deploy-nemoclaw` results |
| `user` | string | `""` | No | Optional task-level override for the SSH username. If omitted, the task falls back to `ssh.user`, `deploy-nemohermes`, or `deploy-nemoclaw` results |
| `sudo_password` | string | `""` | No | Optional password used for `sudo`. If omitted, the task falls back to `ssh.password` |
| `state_dir` | string | `"~/.dante/nemoclaw"` | No | Remote directory used to find NemoHermes/NemoClaw cleanup state |
| `sandbox_name` | string | `""` | No | Existing NemoClaw sandbox containing the NemoHermes deployment. If omitted, the task uses a preceding `deploy-nemohermes` or `deploy-nemoclaw` result when available, otherwise `nemoclaw` |
| `deployment_name` | string | `"nemohermes"` | No | Logical NemoHermes deployment name recorded in task results |
| `purge_cache` | boolean | `false` | No | With default cleanup, remove agent images, checkout and dedicated installer downloads too; cannot be combined with `destroy_command` |
| `destroy_command` | string | `""` | No | Optional shell command executed on the remote host instead of the default NemoClaw destroy flow |

## Results

| Result | Type | Description |
|--------|------|-------------|
| `hostname` | string | Hostname or IP used for SSH |
| `user` | string | SSH user used for cleanup |
| `state_dir` | string | Remote NemoClaw state directory |
| `sandbox_name` | string | NemoClaw sandbox used for cleanup |
| `deployment_name` | string | NemoHermes deployment name |
| `command` | string | Destroy flow or custom command used on the remote host |
| `metrics` | string | Remote metrics JSON path when a custom command writes one |

## Run

```bash
go run ./src/dante execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemohermes.yaml --task destroy-nemohermes
```

## Related Tasks

- `deploy-nemohermes` - Installs and onboards NemoHermes as the alternate deploy path
- `deploy-nemoclaw` - Alternate workflow path for deploying NemoClaw/OpenClaw
- `destroy-nemoclaw` - Removes the base NemoClaw installation for NemoClaw workflows
