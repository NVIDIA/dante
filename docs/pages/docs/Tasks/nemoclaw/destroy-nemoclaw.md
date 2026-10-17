# Destroy NemoClaw

## Overview

The `destroy-nemoclaw` task removes a task-managed NemoClaw installation from an SSH-reachable host.

This task is specialized for cleaning up a DANTE-managed NemoClaw installation. It is not a general-purpose NemoClaw removal workflow for unrelated host installations.

The task removes the NemoClaw sandbox and NemoClaw-managed host state, deletes known NemoClaw inference providers, uninstalls the global `nemoclaw` npm package, restores the Docker daemon state captured by `deploy-nemoclaw`, and removes related runtime containers, volumes and networks. By default it retains images and a clean source checkout for the next deployment. It also stops the VM-local OpenClaw dashboard forward that `validate-nemoclaw` may have kept alive for the Visualizer proxy and the VM-local inference proxy that `deploy-nemoclaw` may have started for loopback-bound vLLM or NIM. It does not remove OpenShell binaries; use `destroy-openshell` for that separate cleanup.

Teardown stops and removes `nemoclaw-openshell-gateway.service` only when its
unit contains the upstream NemoClaw ownership marker. It disables root lingering
only when the deploy task recorded that it enabled it; pre-existing root
lingering and unrelated service units are preserved.

When sudo requires a password, DANTE authenticates before executing cleanup
commands so scripts supplied through standard input remain intact.

Before uninstalling npm packages, teardown removes recognized upstream installer
wrappers for `nemoclaw`, `nemoclaw-acp`, `nemohermes`, and `nemo-deepagents` from
the SSH user's and root's `~/.local/bin`. This also removes dangling wrappers
that would block reinstall. Only exact installer templates targeting the same
CLI in `/usr/bin` or `/usr/local/bin` are removed; unrelated scripts and symlinks
are preserved.

The task always normalizes the remote checkout path to `/var/lib/dante/nemoclaw`, matching the deploy task's checkout location. This persistent cache survives normal destroy and host reboot; `purge_cache: true` removes it.

The task streams remote stdout/stderr into Dante's live task logs, including cleanup commands and remaining-artifact snapshots, so the Visualizer can show the cleanup trace while the task is still running.

## Cache lifecycle

Normal destroy removes identities, pairing grants, credentials, sessions and application
state, including both root and SSH-user `.nemoclaw`, `.openclaw` and their application
cache directories. These directories are not reusable download caches. A new deployment
requires fresh pairing. Archive evidence before cleanup; generated destroy/purge workflows
do this automatically.

Reusable host-installer downloads live separately under `/var/cache/dante/nemoclaw`
(root-only npm, pip and uv caches). Docker images and shared BuildKit layers are retained;
normal destroy performs no global image or builder prune. Redeploy still fetches the
selected source revision, invokes the upstream installer and its security checks, and
checks configured image/model tags for updates. Cache retention is not offline mode.

Generated Spark workspaces provide `purge-nemoclaw-with-ollama` (and matching vLLM/NIM
variants) and `purge-nemoclaw-all`. These archive first and run normal cleanup with
`purge_cache: true`. Purge deletes agent images, source and dedicated installer downloads;
provider model volumes remain controlled by `destroy-ollama.remove_volume` and
`destroy-vllm`/`destroy-nim.remove_cache_volume`. Shared BuildKit caches and global package
caches are intentionally untouched, including by purge. CSP destroy deprovisions the VM,
so its local caches do not survive.

Example override in a generated provider workspace:

```yaml
workflows:
  purge-nemoclaw-with-ollama:
    - name: archive-nemoclaw-run
    - name: destroy-ollama
    - name: destroy-nemoclaw
      config:
        purge_cache: true
```

## Configuration

The `destroy-nemoclaw` task configuration is defined under the `tasks.destroy-nemoclaw` section of your provider YAML file.

For this task, keep secrets out of provider YAML files. Create a `.env` file inside the workspace directory and export it before running Dante.

If you use the same workspace for both deploy and destroy, keep the SSH and sudo credentials in the workspace `.env` file and keep any NemoClaw provider credentials in `.nemoclaw_env`.

Default local workspace: `$HOME/nemoclaw_workspace`

Example workspace file: `$HOME/nemoclaw_workspace/.env`

```bash
SSH_USER="<ssh-user>"
SSH_PASSWORD="<ssh-password>" # optional for key-based SSH
NVIDIA_API_KEY="<nvidia-api-key>"
```

Optional NemoClaw provider credentials file: `$HOME/nemoclaw_workspace/.nemoclaw_env`

```bash
NVIDIA_API_KEY="<nvidia-api-key>"
OPENAI_API_KEY="<openai-api-key>"
ANTHROPIC_API_KEY="<anthropic-api-key>"
GITHUB_TOKEN="<github-token>"
```

```yaml
global:
  environment: "noop"
  exec_mode: "standard"
  block_on_exit: "always"
  visualizer:
    host: "0.0.0.0"
    port: 8888
    enabled: true
  streamer:
    enabled: false

ssh:
  ip_address: "nemoclaw-host.example.internal"
  user: ""
  ssh_key_path: ""
  password: ""

tasks:
  deploy-nemoclaw:
    nemoclaw_credentials_file: ".nemoclaw_env"
    nemoclaw_repo_ref: "main"
    sandbox_name: "nemoclaw"
    public_dashboard_forward: false

  destroy-nemoclaw:
    sandbox_name: "nemoclaw"
    dashboard_port: 18789

  archive-nemoclaw-run: {}

workflows:
  deploy:
    - name: deploy-nemoclaw
  destroy:
    - name: archive-nemoclaw-run
    - name: destroy-nemoclaw
```

This mirrors the current workspace structure in `$HOME/nemoclaw_workspace/dante-ollama-nemoclaw.yaml`. Keep secrets in the workspace `.env` file and leave the password fields blank in YAML when key-based SSH is available.

When `ssh.ip_address` is set at the top level and the SSH user is set by either `ssh.user` or `SSH_USER`, you do not need to set `tasks.destroy-nemoclaw.hostname` or `tasks.destroy-nemoclaw.user`.

For SSH authentication, Dante tries key-based auth first. It checks `ssh.ssh_key_path` when set, then private keys in `$WORKSPACE/.dante/ssh`, such as the key generated by `provision-nemoclaw-vm`. If all key attempts fail or no key is present, it falls back to `ssh.password` from provider YAML or `SSH_PASSWORD` from the workspace `.env` file. The SSH user can come from `ssh.user` or `SSH_USER`. When neither `sudo_password` nor `ssh.password` is set, remote sudo commands run with `sudo -n` for passwordless sudo hosts such as standard EC2 Ubuntu images.

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the entire task is skipped |
| `hostname` | string | `""` | No | Optional task-level override for the NemoClaw host name or IP address. If omitted, the task falls back to `ssh.ip_address` |
| `user` | string | `""` | No | Optional task-level override for the SSH username used to connect to the NemoClaw host. If omitted, the task falls back to `ssh.user` |
| `sudo_password` | string | `""` | No | Optional task-level override for the password used for `sudo` on the NemoClaw host. If omitted, the task falls back to `ssh.password` |
| `install_dir` | string | `"/var/lib/dante/nemoclaw"` | No | Remote NemoClaw clone directory to remove during cleanup. The task currently normalizes this to `/var/lib/dante/nemoclaw` |
| `state_dir` | string | `"~/.dante/nemoclaw"` | No | Remote directory containing task-managed backup files and cleanup markers |
| `sandbox_name` | string | `"my-assistant"` | No | Sandbox name to destroy before removing host-side NemoClaw artifacts |
| `dashboard_port` | integer | `0` | No | Optional OpenClaw dashboard port to clean up. When unset, the task reads `validate.env` or `deploy.env` and falls back to `18789` |
| `remove_install_dir` | boolean | `false` | No | If true, remove the cloned NemoClaw repository from the remote host |
| `remove_related_docker_artifacts` | boolean | `true` | No | If true, remove Docker containers, volumes, and networks whose names match `nemoclaw`, `openclaw`, or `openshell` |
| `remove_docker_images` | boolean | `false` | No | Also remove matching images during related-artifact cleanup |
| `purge_cache` | boolean | `false` | No | Force related-artifact cleanup and remove matching images, the checkout and `/var/cache/dante/nemoclaw`; overrides retention toggles. Does not prune shared BuildKit caches or provider model volumes |
| `remove_docker_group_membership` | boolean | `false` | No | If true, remove the target user from the `docker` group when `deploy-nemoclaw` added that membership |

`NVIDIA_API_KEY` is not a `destroy-nemoclaw` parameter, but if you reuse the same workspace for deploy and destroy, keep exporting the workspace `.env` file because deploy reads `NVIDIA_API_KEY` from the environment rather than from provider YAML.

## Examples

### Basic Cleanup

```yaml
global:
  environment: "noop"
  exec_mode: "standard"
  block_on_exit: "always"
  visualizer:
    host: "0.0.0.0"
    port: 8888
    enabled: true
  streamer:
    enabled: false

ssh:
  ip_address: "nemoclaw-host.example.internal"
  user: ""
  password: ""

tasks:
  deploy-nemoclaw:
    sudo_password: ""
    nemoclaw_credentials_file: ".nemoclaw_env"
    sandbox_name: "my-assistant"

  destroy-nemoclaw:
    sandbox_name: "my-assistant"
    dashboard_port: 18789

workflows:
  deploy:
    - name: deploy-nemoclaw
  destroy:
    - name: archive-nemoclaw-run
    - name: destroy-nemoclaw
```

Create `$HOME/nemoclaw_workspace/.env`:

```bash
SSH_USER="<ssh-user>"
SSH_PASSWORD="<ssh-password>"
NVIDIA_API_KEY="<nvidia-api-key>"
```

Optional `$HOME/nemoclaw_workspace/.nemoclaw_env`:

```bash
NVIDIA_API_KEY="<nvidia-api-key>"
OPENAI_API_KEY="<openai-api-key>"
ANTHROPIC_API_KEY="<anthropic-api-key>"
GITHUB_TOKEN="<github-token>"
```

### Keep the Clone and Docker Group Membership

```yaml
global:
  environment: "noop"
  exec_mode: "standard"
  block_on_exit: "always"
  visualizer:
    host: "0.0.0.0"
    port: 8888
    enabled: true
  streamer:
    enabled: false

ssh:
  ip_address: "nemoclaw-host.example.internal"
  user: "<ssh-user>"
  password: ""

tasks:
  deploy-nemoclaw:
    sudo_password: ""
    nemoclaw_credentials_file: ".nemoclaw_env"
    sandbox_name: "my-assistant"

  destroy-nemoclaw:
    sandbox_name: "my-assistant"
    remove_install_dir: false
    remove_docker_group_membership: false

workflows:
  deploy:
    - name: deploy-nemoclaw
  destroy:
    - name: archive-nemoclaw-run
    - name: destroy-nemoclaw
```

## How It Works

1. Opens an SSH connection to the NemoClaw host using `hostname` and `user`, falling back to the top-level `ssh:` block when task fields are omitted
2. Stops the forwarded NemoClaw dashboard port if it is still active
3. Stops the Dante-managed local inference proxy recorded in `deploy.env`, including pid-file cleanup for failed install attempts
4. Stops matching `openshell ssh-proxy` and local SSH forward processes for the NemoClaw sandbox
5. Deletes the configured NemoClaw sandbox and destroys the matching OpenShell gateway, plus the legacy `nemoclaw` gateway when the sandbox name differs
6. Deletes the known NemoClaw-managed inference providers
7. Uninstalls the global `nemoclaw` npm package
8. Removes `~/.nemoclaw`, `~/.config/openshell`, `~/.config/nemoclaw`, `~/.openclaw`, `~/.cache/nemoclaw`, and `~/.cache/openclaw`
9. Removes related runtime containers, volumes and networks when enabled; images are retained unless `remove_docker_images` or `purge_cache` is true
10. Restores the prior `/etc/docker/daemon.json` snapshot captured by `deploy-nemoclaw` and reloads Docker when `default-runtime` or `runtimes` changed. It refuses differences in other settings, including registry and network configuration, retaining the snapshot for recovery
11. Optionally removes Docker group membership if the deploy task added it
12. Resets tracked checkout files and removes all ignored/untracked files (including `.env`, `node_modules` and `dist`), or removes the checkout when requested. Preserves dedicated package downloads but removes npm diagnostic logs; purge removes the dedicated download cache too
13. Removes the task-owned state directory and prints any remaining related artifacts

## Caveats

- The task restores only the Docker daemon snapshot captured by `deploy-nemoclaw`
- `remove_related_docker_artifacts` uses name matching and may remove other OpenShell or OpenClaw runtime artifacts on the same host (and images when explicitly requested)
- Removing Docker group membership is disabled by default because it can disrupt other host workflows
- Export the workspace `.env` file so password fallback values such as `SSH_USER`, `SSH_PASSWORD`, or `NEMOCLAW_SUDO_PASSWORD` are available to Dante when the same workspace is reused for deploy and destroy
- If deploy uses `nemoclaw_credentials_file`, keep that `.nemoclaw_env` file alongside the provider YAML files in the same workspace so repeated deploy and destroy runs keep a consistent workspace layout
- The task-level `hostname` and `user` fields are optional if the top-level `ssh:` block is already populated

## Run

From `src/dante`:

```bash
set -a && source "$HOME/nemoclaw_workspace/.env" && set +a
go run . execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --task destroy-nemoclaw
```

Configure `global.block_on_exit: always` and enable the Visualizer in the
workspace YAML. The container example assumes Visualizer host `0.0.0.0` and
port `8888`; match both published ports to the YAML when using another port.
Stop the runner explicitly after inspecting its report.

Containerized run from the repository root:

```bash
docker build --progress=plain -t dante-local-run -f Dockerfile.dante . && \
  docker run --rm \
    --name dante-local-run \
    --publish 127.0.0.1:8888:8888 \
    --env-file "$HOME/nemoclaw_workspace/.env" \
    -v "$HOME/nemoclaw_workspace:/workspace" \
    dante-local-run \
    execute --workspace /workspace --config dante-ollama-nemoclaw.yaml --workflow destroy-nemoclaw-with-ollama
```

In container runs, mount the workspace so `/workspace/.dante/ssh` is visible; keys generated by `provision-nemoclaw-vm` are then available to destroy without a separate key mount.

## Verify

```bash
ssh <ssh-user>@nemoclaw-host.example.internal 'test -d /var/lib/dante/nemoclaw/.git'
ssh <ssh-user>@nemoclaw-host.example.internal 'test ! -d ~/.dante/nemoclaw'
ssh <ssh-user>@nemoclaw-host.example.internal 'if command -v docker >/dev/null 2>&1; then ! docker ps -a --format "{{.Names}}" | grep -E "nemoclaw|openclaw|openshell"; fi'
```

## Related Tasks

- `deploy-nemoclaw` - Clones and installs NemoClaw on an SSH-reachable host
- `destroy-openshell` - Removes the OpenShell binaries installed by `deploy-openshell`
- `destroy-ollama` - Removes the Ollama local inference provider before NemoClaw teardown
- `destroy-vllm` - Removes the vLLM local inference provider before NemoClaw teardown
- `deprovision-nemoclaw-vm` - Removes a provisioned AWS GPU VM after NemoClaw teardown
