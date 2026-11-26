# Deploy OpenShell

## Overview

The `deploy-openshell` task installs a pinned OpenShell release onto the NemoClaw host before `deploy-nemoclaw` runs.

The task owns only the OpenShell binary installation. It installs the same downloaded `openshell` binary into the locations that NemoClaw and root-owned onboarding flows expect:

- `~/.local/bin/openshell`
- `/usr/local/bin/openshell`
- `/root/.local/bin/openshell`

Use this task before `deploy-nemoclaw` when you want Dante to control the OpenShell version independently from the raw NemoClaw installer.

The task only requires SSH reachability to the target host. It does not bind public ports, publish dashboard links, or depend on the OpenClaw Visualizer proxy. Remote install stdout/stderr is streamed into the Visualizer Logs tab while the task runs and is still captured for diagnostics.

## Configuration

```yaml
tasks:
  deploy-openshell:
    openshell_version: "v0.0.39"

  deploy-nemoclaw:
    sandbox_name: "nemoclaw"

workflows:
  deploy:
    - name: deploy-openshell
    - name: deploy-nemoclaw
```

When `ssh.ip_address` is set at the top level and the SSH user is set by either `ssh.user` or `SSH_USER`, you do not need to set `tasks.deploy-openshell.hostname` or `tasks.deploy-openshell.user`.

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, skip the task |
| `hostname` | string | `""` | No | Optional task-level override for the NemoClaw host. If omitted, the task falls back to `ssh.ip_address` |
| `user` | string | `""` | No | Optional task-level override for the SSH username. If omitted, the task falls back to `ssh.user` |
| `sudo_password` | string | `""` | No | Optional password used for `sudo`. If omitted, the task falls back to `ssh.password` |
| `state_dir` | string | `"~/.dante/nemoclaw"` | No | Remote directory used for OpenShell install metrics |
| `openshell_version` | string | `"v0.0.39"` | No | OpenShell release tag to install |

## Results

| Result | Type | Description |
|--------|------|-------------|
| `hostname` | string | Hostname or IP used for SSH |
| `user` | string | SSH user used for the install |
| `openshell_version` | string | Requested OpenShell release tag |
| `installed_version` | string | Version reported by the user-visible `openshell` binary |
| `installed_root_version` | string | Version reported by the root-visible `openshell` binary |
| `user_path` | string | User-local install path |
| `system_path` | string | System install path |
| `root_path` | string | Root-local install path |
| `metrics` | string | Remote metrics JSON path |

## How It Works

1. Opens an SSH connection to the target host
2. Resolves the remote OS and architecture for the OpenShell release asset
3. Downloads the release tarball and checksums from GitHub
4. Verifies the checksum
5. Installs `openshell` into the user, system, and root-local paths
6. Verifies both the user and root `openshell --version` output
7. Writes `deploy-openshell-metrics.json` under `state_dir`

## Run

```bash
DANTE_GLOBAL_BLOCKONEXIT=never \
go run ./src/dante execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --task deploy-openshell
```

## Related Tasks

- `deploy-nemoclaw` - Runs the raw NemoClaw install after OpenShell is present
- `destroy-openshell` - Removes the OpenShell binaries installed by this task
- `validate-nemoclaw` - Runs Dante post-install validation after NemoClaw deploy
