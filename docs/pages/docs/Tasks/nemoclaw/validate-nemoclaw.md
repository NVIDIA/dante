# Validate NemoClaw

Sandbox container discovery uses OpenShell ownership labels in the default
workspace and namespace, with a fallback for legacy names. Multiple matches
are rejected instead of selecting an arbitrary container.

## Overview

The `validate-nemoclaw` task runs Dante-owned post-install validation against a NemoClaw sandbox after `deploy-nemoclaw` or `deploy-nemohermes` has completed.

This task exists so operators can distinguish a raw upstream NemoClaw installer failure from a Dante validation failure. The deploy task should answer "did the installer finish"; `validate-nemoclaw` should answer "can Dante reach and verify the installed sandbox and the selected agent runtime".

## Configuration

```yaml
tasks:
  connect-nemoclaw-vm:
    forwards:
      - name: "agent-dashboard"
        local: "127.0.0.1:18789"
        remote: "127.0.0.1:18789"
      - name: "nemohermes-dashboard"
        local: "127.0.0.1:19121"
        remote: "127.0.0.1:9119"
      - name: "ollama-api"
        local: "127.0.0.1:11134"
        remote: "127.0.0.1:11434"
      - name: "openai-runtime-api"
        local: "127.0.0.1:18000"
        remote: "127.0.0.1:8000"

  deploy-nemoclaw:
    sandbox_name: "nemoclaw"
    public_dashboard_forward: false

  validate-nemoclaw:
    sandbox_name: "nemoclaw"
    nemoclaw_credentials_file: ".nemoclaw_env"
    public_dashboard_forward: false
    keep_dashboard_forward: true

workflows:
  deploy:
    - name: connect-nemoclaw-vm
    - name: deploy-nemoclaw
    - name: validate-nemoclaw
```

When `validate-nemoclaw` follows `deploy-nemoclaw` or `deploy-nemohermes` in the same workflow, it inherits the host, user, selected dashboard port, state directory, and validation agent from the deploy result and remote `deploy.env` when those values are not configured directly.

The dashboard forwarding booleans are intentionally owned by `validate-nemoclaw` YAML. This prevents stale `PUBLIC_DASHBOARD_FORWARD=true` values in a remote `deploy.env` from reopening a `0.0.0.0` listener when the workspace is using the static Visualizer proxy and SSH-forward pattern.

For OpenClaw runs, the VM-local or public dashboard/control-port forward prefers an OpenShell SSH local forward to the sandbox loopback endpoint. The Docker-IP Python proxy is only a fallback when the OpenShell SSH path is unavailable or unhealthy, so host-side tools such as AIPerf see the same gateway behavior as commands run inside the sandbox.

Keep both `global.visualizer.openclaw_proxy` and `global.visualizer.hermes_proxy` configured when a workspace can run either agent path. OpenClaw runs publish only the tokenized OpenClaw dashboard link. Hermes runs publish only the NemoHermes dashboard link through `hermes_proxy`.

Validation script stdout/stderr is streamed into the Visualizer Logs tab while the task runs, and the combined output is still captured for failure diagnostics.

Each OpenClaw chat completion smoke request uses `validation_timeout_seconds` as its maximum duration, through either the host forward or sandbox-local fallback. This is a per-request limit, not an overall workflow deadline; the smoke payload remains limited to eight output tokens with reasoning disabled.

For OpenClaw runs, validation writes sanitized OpenAI-compatible chat response probes before AIPerf runs. The OpenClaw agent probe is stored at `state_dir/openclaw-chat-completion-probe.json`, and the inferred direct backend probe is stored at `state_dir/direct-backend-chat-completion-probe.json` when a provider endpoint can be inferred from `deploy.env` or provider state. These artifacts include response status, header names, body preview, parsed `object` values, and whether the response looks OpenAI-compatible.

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, skip the task |
| `hostname` | string | `""` | No | Optional task-level override for the NemoClaw host. If omitted, the task falls back to `ssh.ip_address` or a prior deploy result |
| `user` | string | `""` | No | Optional task-level override for the SSH username. If omitted, the task falls back to `ssh.user` or a prior deploy result |
| `sudo_password` | string | `""` | No | Optional password used for `sudo`. If omitted, the task falls back to `ssh.password` |
| `state_dir` | string | `"~/.dante/nemoclaw"` | No | Remote directory where `deploy-nemoclaw` wrote `deploy.env` and where validation metrics are stored |
| `sandbox_name` | string | `"my-assistant"` | No | NemoClaw/OpenShell sandbox name to validate |
| `agent_name` | string | `"auto"` | No | Agent runtime to validate. `auto` infers `hermes` from `deploy-nemohermes` results or `deploy.env`; supported explicit values are `openclaw` and `hermes` |
| `dashboard_port` | integer | `0` | No | Optional OpenClaw dashboard port override. Hermes validation uses `hermes_dashboard_port` instead. When unset, the task reads `DASHBOARD_PORT` from `deploy.env` and falls back to `18789` |
| `hermes_api_port` | integer | `8642` | No | VM-local OpenShell forward port where the NemoHermes API exposes `/v1` during Hermes validation |
| `hermes_dashboard_port` | integer | `9119` | No | VM-local OpenShell forward port where the native NemoHermes dashboard is exposed during Hermes validation |
| `reboot_before_validation` | boolean | `false` | No | Disruptive opt-in: reboot the target and require automatic recovery before validation can repair anything |
| `reboot_timeout_seconds` | integer | `1800` | No | Maximum wait for a new host boot ID and successful DANTE boot recovery |
| `validation_timeout_seconds` | integer | `300` | No | Maximum seconds per sandbox/dashboard readiness wait and per OpenClaw chat completion request |
| `nemoclaw_credentials_file` | string | `""` | No | Optional workspace-local env file. When set, validation checks that those keys exist in the NemoClaw and OpenClaw credential stores |
| `public_dashboard_forward` | boolean | `false` | No | OpenClaw-only. If true, validate and leave a public dashboard forward on `0.0.0.0:<dashboard-port>`. If false, use a VM-local forward on `127.0.0.1:<dashboard-port>` |
| `keep_dashboard_forward` | boolean | `false` | No | OpenClaw-only. If true, leave the VM-local dashboard forward running after successful validation so a Dante-owned SSH tunnel and Visualizer proxy can reach OpenClaw without exposing the dashboard publicly |

## Results

| Result | Type | Description |
|--------|------|-------------|
| `hostname` | string | Hostname or IP used for SSH |
| `user` | string | SSH user used for validation |
| `state_dir` | string | Remote state directory |
| `sandbox_name` | string | Sandbox name validated |
| `agent_name` | string | Agent runtime validated: `openclaw` or `hermes` |
| `dashboard_url` | string | Dashboard URL selected by validation. For Hermes this is the NemoHermes dashboard, while API health is checked separately at `/v1/health` through the VM-local API forward |
| `openclaw_api_base_url` | string | OpenClaw API base URL that passed validation |
| `metrics` | string | Remote metrics JSON path |

## Validation Checks

The task performs the Dante-owned checks that were previously embedded in deploy:

1. Reads `deploy.env` when present
2. Waits for the configured sandbox to be `Ready`
3. Determines whether the run deployed OpenClaw or Hermes
4. Refreshes the OpenClaw gateway inside the sandbox for OpenClaw runs
5. Skips OpenClaw gateway refresh and token extraction for Hermes runs
6. For Hermes runs, checks the NemoHermes API health endpoint on `hermes_api_port` and the native NemoHermes dashboard on `hermes_dashboard_port`. The native dashboard must have been enabled during onboarding with `NEMOCLAW_HERMES_DASHBOARD=1`; changing that after the sandbox is running requires re-onboarding or rebuilding the sandbox.
7. Creates a local or public dashboard/control-port forward
8. Checks that the forwarded dashboard/control port answers HTTP
9. Runs `nemoclaw status`
10. Extracts the OpenClaw gateway token for OpenClaw runs
11. Probes the OpenClaw models and chat completion APIs for OpenClaw runs
12. Probes the direct backend chat completion API when Dante can infer the provider endpoint
13. Optionally checks credential-store keys from `nemoclaw_credentials_file`
14. Writes `validate-nemoclaw-metrics.json` and validation diagnostics under `state_dir`

## Examples

### Validate After a Raw Deploy

```yaml
workflows:
  raw-install:
    - name: connect-nemoclaw-vm
    - name: deploy-openshell
    - name: deploy-nemoclaw

  validate:
    - name: connect-nemoclaw-vm
    - name: validate-nemoclaw

tasks:
  validate-nemoclaw:
    public_dashboard_forward: false
    keep_dashboard_forward: true
```

Run the install first:

```bash
go run . execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --workflow raw-install
```

Then run validation independently:

```bash
go run . execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --workflow validate
```

### Validate a Public Dashboard Forward

```yaml
tasks:
  validate-nemoclaw:
    sandbox_name: "nemoclaw"
    public_dashboard_forward: true
```

With `public_dashboard_forward: true`, validation leaves the host listener running on `0.0.0.0:<dashboard-port>` when the checks pass.

### Validate Through the Visualizer Proxy

```yaml
global:
  block_on_exit: "always"
  visualizer:
    enabled: true
    host: "0.0.0.0"
    port: 8888
    openclaw_proxy:
      enabled: true
      path: "/proxy/openclaw/"
      local_host: "127.0.0.1"
      local_port: 18789
    hermes_proxy:
      enabled: true
      path: "/proxy/nemohermes/"
      local_host: "127.0.0.1"
      local_port: 19121

tasks:
  connect-nemoclaw-vm:
    forwards:
      - name: "agent-dashboard"
        local: "127.0.0.1:18789"
        remote: "127.0.0.1:18789"
      - name: "nemohermes-dashboard"
        local: "127.0.0.1:19121"
        remote: "127.0.0.1:9119"
      - name: "ollama-api"
        local: "127.0.0.1:11134"
        remote: "127.0.0.1:11434"
      - name: "openai-runtime-api"
        local: "127.0.0.1:18000"
        remote: "127.0.0.1:8000"

  validate-nemoclaw:
    public_dashboard_forward: false
    keep_dashboard_forward: true
```

With this pattern, OpenClaw uses remote `18789` while NemoHermes uses the native remote `9119` dashboard forward. `connect-nemoclaw-vm` carries the selected dashboard back to Dante, and the Visualizer serves the browser-facing `/proxy/openclaw/` URL for OpenClaw runs or `/proxy/nemohermes/` for NemoHermes dashboard runs. The optional inference forwards carry Ollama on remote `11434` and whichever OpenAI-compatible runtime, vLLM or NIM, is active on remote `8000`.

## Related Tasks

- `deploy-nemoclaw` - Runs the raw upstream NemoClaw install
- `connect-nemoclaw-vm` - Opens local SSH forwards used by the Visualizer proxy
- `agent-eval` - Runs deterministic task-efficacy checks after validation
- `deploy-openshell` - Installs OpenShell before NemoClaw deploy
- `destroy-nemoclaw` - Removes NemoClaw and its sandbox

Native OpenShell sandboxes are probed through OpenShell execution in the agent network namespace. Gateway recovery uses the native OpenClaw restart handoff instead of terminating supervised processes.

For native OpenShell, DANTE asks NemoClaw to verify or recover its existing loopback dashboard forward. It does not replace a healthy native listener with a competing SSH tunnel.
