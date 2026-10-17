# Deploy NemoClaw

The default NemoClaw source ref is `main`. Each deploy installs from the selected
checkout and logs its resolved commit; the remote `deploy.env` state records
`NEMOCLAW_REPO_REF` and `NEMOCLAW_SOURCE_REVISION`.

For current upstream releases on systemd hosts, DANTE prepares the root user
manager and supplies its session-bus environment to the root-owned installer.
Root lingering is enabled when needed and recorded in
`state_dir/root-linger.added` so teardown can restore the previous setting.

Sandbox container discovery uses OpenShell ownership labels in the default
workspace, including generated gateway namespaces, with a fallback for legacy names. Multiple matches
are rejected instead of selecting an arbitrary container.

## Overview

The `deploy-nemoclaw` task connects to a NemoClaw host over SSH, clones the upstream NemoClaw repository, runs the legacy `setup-spark.sh` helper when the checked-out ref includes it, and then runs the upstream NemoClaw installer.

This task is intentionally limited to the raw NemoClaw install flow. It does not install OpenShell and it does not run Dante-owned post-install gateway, dashboard, API, or credential validation. Use `deploy-openshell` before this task when you need Dante to pin OpenShell, and run `validate-nemoclaw` after this task when you want Dante's post-install checks.

The task refreshes the remote checkout at `/var/lib/dante/nemoclaw`, preserving ignored build artifacts when the existing repository matches, and keeps task state in `~/.dante/nemoclaw`. Before installation it removes only exact upstream CLI wrapper templates, including stale wrappers left after a reboot clears the temporary checkout. Custom executables and symlinks are preserved.

For Ollama, DANTE preserves the authenticated OpenShell inference route and sets the selected OpenClaw model's `compat.maxTokensField` to `max_tokens`. Ollama does not consume the OpenAI adapter's default `max_completion_tokens` field. This applies the requested cap to each model call without changing agent reasoning settings; a multi-step agent run can still make several model calls.

For Ollama's `nemotron-3-nano:30b` and `nemotron-3.5-lightning:30b`, DANTE also declares reasoning support and maps the configured `off` mode to Ollama's literal `reasoning_effort: "none"`. This capability metadata preserves the configured `thinkingDefault` mode: `off` disables reasoning, while an explicit mode such as `high` remains available. Other models and providers keep their reasoning metadata.

After a successful OpenClaw install, the task extracts the OpenClaw gateway token and publishes a tokenized Visualizer proxy URL in the Dante links section. Browsers reach OpenClaw through the Visualizer proxy; the OpenClaw dashboard itself can remain bound to `127.0.0.1` on the NemoClaw host. Run `connect-nemoclaw-vm` earlier in the workflow to create the SSH local forward that backs this proxy. When the shared installer is invoked with `agent_name: hermes`, Dante skips the OpenClaw dashboard link because Hermes does not expose the OpenClaw browser UI.

For OpenClaw diagnostics, this task starts a host-side OTEL collector by default and passes `NEMOCLAW_OPENCLAW_OTEL=1` plus the configured OTLP/HTTP endpoint to the NemoClaw installer. OpenClaw runs inside the OpenShell sandbox, so the default endpoint is `http://host.openshell.internal:4318`. NemoHermes deploys do not enable this OpenClaw-specific collector path.

## Spark Workflow Ownership

DANTE owns Spark image pulls, model downloads, cache preparation, deployment,
validation and cleanup. Run these operations through DANTE tasks; do not add
manual SSH prefetches, download containers or installation patches alongside a
workflow. Read-only diagnostics are available for troubleshooting. Implement
required automation in DANTE tasks and their `pkg` clients so the generated
workspace runs unattended with the same behavior and task history.

The generated all-provider workflow currently downloads each provider's image
and model during its deployment, in Ollama, vLLM, then NIM order. It does not
prefetch all providers at startup. Retained images and model volumes are reused
according to the configured cache and pull settings.

## Workspace Skill Export

For local-agent workspace generation, Dante can export the NemoClaw skill
collection into a mounted workspace before the actual workflow run:

```bash
docker run --rm \
  -v "$HOME/nemoclaw_workspace_csp:/out/workspace" \
  dante-local-run \
  skills export nemoclaw --workspace /out/workspace
```

This creates
`$HOME/nemoclaw_workspace_csp/skills/nemoclaw/exercise-nemoclaw-workflows/`.
The local agent can use that exported skill and its `generate_workspace.py`
script to create Spark or CSP workspaces, then run a second Dante container for
`deploy-nemoclaw`, `deploy-nemohermes`, AIPerf, archive, or cleanup workflows.

## Configuration

The `deploy-nemoclaw` task configuration is defined under `tasks.deploy-nemoclaw` in a provider YAML file.

Keep secrets out of provider YAML files. Put SSH fallback values and environment-only installer inputs in the workspace `.env` file, and put provider credentials that should be staged for NemoClaw/OpenClaw in `.nemoclaw_env`.

```bash
SSH_USER="<ssh-user>"
SSH_PASSWORD="<ssh-password>"
NVIDIA_API_KEY="<nvidia-api-key>"
```

```bash
NVIDIA_API_KEY="<nvidia-api-key>"
GITHUB_TOKEN="<github-token>"
```

```yaml
global:
  environment: "noop"
  exec_mode: "standard"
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

ssh:
  ip_address: "nemoclaw-host.example.internal"
  user: ""
  password: ""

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

  deploy-openshell:
    openshell_version: "v0.0.39"

  deploy-nemoclaw:
    nemoclaw_credentials_file: ".nemoclaw_env"
    nemoclaw_repo_ref: "main"
    sandbox_name: "nemoclaw"
    inference_provider: "nvidia"

  validate-nemoclaw:
    nemoclaw_credentials_file: ".nemoclaw_env"
    sandbox_name: "nemoclaw"

  destroy-nemoclaw:
    sandbox_name: "nemoclaw"

  destroy-openshell: {}

workflows:
  deploy:
    - name: connect-nemoclaw-vm
    - name: deploy-openshell
    - name: deploy-nemoclaw
    - name: validate-nemoclaw
  destroy:
    - name: destroy-nemoclaw
    - name: destroy-openshell
```

Use `agent-dashboard` for OpenClaw agents and `nemohermes-dashboard` for Hermes agents; a workflow only needs the dashboard forward for its selected agent. The `ollama-api` forward is separate and only needed when the runtime itself must be reachable through the tunnel.

When `ssh.ip_address` is set at the top level and the SSH user is set by either `ssh.user` or `SSH_USER`, you do not need to set `tasks.deploy-nemoclaw.hostname` or `tasks.deploy-nemoclaw.user`.

For SSH authentication, Dante tries key-based auth first. It checks `ssh.ssh_key_path` when set, then private keys in `$WORKSPACE/.dante/ssh`, such as the key generated by `provision-nemoclaw-vm`. If all key attempts fail or no key is present, it falls back to `ssh.password` from provider YAML or `SSH_PASSWORD` from the workspace `.env` file. The SSH user can come from `ssh.user` or `SSH_USER`. When neither `sudo_password` nor `ssh.password` is set, remote sudo commands run with `sudo -n`.

Set `inference_provider` to select the provider used during NemoClaw onboarding. The default is `nvidia`. Use `auto` when the selected workflow runs `deploy-ollama`, `deploy-vllm`, or `deploy-nim` before `deploy-nemoclaw`; Dante then infers the provider, endpoint, and model from that runtime task result. You can still set `ollama`, `vllm`, or `nim` explicitly when using a fixed workflow. Ollama publishes on host loopback (`127.0.0.1:11434`); current NemoClaw supplies authenticated sandbox proxy access, and DANTE preserves that route. vLLM and NIM can use a sandbox-facing endpoint such as `http://host.openshell.internal:8000/v1`. For legacy loopback-bound vLLM or NIM configs, Dante can still start a VM-local inference proxy when `inference_endpoint_url` is empty. Set a concrete endpoint when targeting an already-running external service or when you want the workspace to be retryable without a prior runtime deploy result. `native-vllm` remains accepted as a compatibility alias for older local Dante images. Dante can also load these values from the workspace environment using `NEMOCLAW_PROVIDER`, `NEMOCLAW_MODEL`, `NEMOCLAW_ENDPOINT_URL`, `NEMOCLAW_PREFERRED_API`, and `COMPATIBLE_API_KEY`.

Generated hosted provider workflows do not need a runtime deploy task. They currently target NVIDIA-hosted inference with `inference_provider: "nvidia"` and `NVIDIA_API_KEY`. Use `deploy-nvidia-hosted-nemoclaw` for OpenClaw/NemoClaw and `deploy-nvidia-hosted-deepcode` for the DeepCode path. Use `inference_provider: "custom"` with `inference_endpoint_url`, `inference_model`, `inference_preferred_api: "openai-completions"`, and `COMPATIBLE_API_KEY` for other OpenAI-compatible hosted endpoints when those are intentionally added.

Leave `agent_name` unset or set to `openclaw` for the normal OpenClaw install path. `deploy-nemohermes` sets this to `hermes` internally when it delegates to the shared NemoClaw installer flow.

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, skip the task |
| `hostname` | string | `""` | No | Optional task-level override for the NemoClaw host. If omitted, the task falls back to `ssh.ip_address` |
| `user` | string | `""` | No | Optional task-level override for the SSH username. If omitted, the task falls back to `ssh.user` |
| `sudo_password` | string | `""` | No | Optional password used for `sudo`. If omitted, the task falls back to `ssh.password` |
| `repo_url` | string | `"https://github.com/NVIDIA/NemoClaw.git"` | No | Git URL used to clone NemoClaw onto the host |
| `nemoclaw_repo_ref` | string | `"main"` | No | Git branch, tag, or full commit SHA fetched explicitly for both fresh and reused checkouts; an unavailable ref fails deployment |
| `nemoclaw_credentials_file` | string | `""` | No | Optional workspace-local env file containing provider credentials. If set, Dante writes the parsed keys to NemoClaw and OpenClaw credential stores before `install.sh` runs |
| `boot_recovery` | boolean | `true` | No | Install DANTE boot recovery on Linux systemd hosts; use native sandbox start to restore agent processes and loopback forwards after reboot |
| `install_dir` | string | `"/var/lib/dante/nemoclaw"` | No | Remote checkout refreshed from the selected ref, preserving installed build artifacts until upstream rebuilds them |
| `state_dir` | string | `"~/.dante/nemoclaw"` | No | Remote directory used for task-managed state, failure artifacts, metrics, and `deploy.env` |
| `sandbox_name` | string | `"my-assistant"` | No | Sandbox name supplied to NemoClaw onboarding |
| `sandbox_gpu` | boolean | `true` | No | Set to `false` to pass `NEMOCLAW_SANDBOX_GPU=0` and force CPU sandbox behavior. The default leaves upstream sandbox GPU auto-detection enabled |
| `policy_answer` | string | `""` | No | Answer fed to the final policy-preset prompt. Leave empty to accept the suggested presets |
| `policy_presets` | string | `"local-inference,npm,pypi,brew,github,huggingface,brave,weather,public-reference,slack,discord,telegram,wechat,whatsapp,jira,outlook,openclaw-pricing,openclaw-diagnostics-otel-local"` | No | Comma-separated presets passed as `NEMOCLAW_POLICY_PRESETS` during non-interactive onboarding. Set `policy_answer: skip` to disable policy preset application |
| `install_timeout_seconds` | integer | `1200` | No | Maximum seconds to wait for the upstream `install.sh` flow |
| `onboard_session_mode` | string | `"auto"` | No | How to handle an existing onboarding session. Supported values are `auto`, `fresh`, `resume`, and `none` |
| `inference_provider` | string | `"nvidia"` | No | Inference provider supplied to NemoClaw onboarding. Supported values include `auto`, `nvidia`, `ollama`, `vllm`, `native-vllm`, `custom`, `routed`, `nim`, and `install-vllm`. `auto` infers Ollama, vLLM, or NIM from a preceding runtime deploy task in the selected workflow. Local runtime results use direct `host.openshell.internal` endpoints when the runtime is wildcard-bound; `native-vllm` is a compatibility alias |
| `inference_model` | string | `""` | No | Model ID or tag passed as `NEMOCLAW_MODEL` |
| `inference_endpoint_url` | string | `""` | No | Endpoint URL passed as `NEMOCLAW_ENDPOINT_URL`. Required for `custom`; optional for local runtimes when the provider task runs earlier. Standard generated workspaces set `host.openshell.internal` endpoints explicitly for retryability |
| `inference_preferred_api` | string | `""` | No | Optional compatible API mode, such as `openai-completions` |
| `compatible_api_key` | string | `"dummy"` | No | API key passed as `COMPATIBLE_API_KEY` for custom OpenAI-compatible endpoints |
| `ollama_require_tools` | boolean | `true` | No | With `inference_provider: "ollama"`, pass `NEMOCLAW_OLLAMA_REQUIRE_TOOLS=0` when false so NemoClaw can onboard chat-capable Ollama models that do not satisfy the strict structured tool-call probe |
| `inference_proxy_enabled` | boolean | `true` | No | Enables the VM-local proxy fallback for loopback-bound local vLLM and NIM deploy results. Wildcard-bound runtimes use the direct host endpoint instead. Dante patches the cloned NemoClaw `local-inference` policy preset before `install.sh` for either path |
| `inference_proxy_host` | string | `"host.openshell.internal"` | No | Host name written into direct local inference endpoint URLs and proxy fallback URLs for the OpenShell sandbox |
| `inference_proxy_bind_host` | string | `"0.0.0.0"` | No | Host interface where the VM-local inference proxy listens when a loopback-bound runtime requires proxying |
| `inference_proxy_port` | integer | `0` | No | Fixed sandbox-facing inference proxy port. When unset, Dante uses the runtime port plus 10000 for the proxy fallback, for example `18000` for a runtime on `8000` |
| `openclaw_otel_enabled` | boolean | `true` | No | If true, start the task-managed host-side OTEL collector and pass `NEMOCLAW_OPENCLAW_OTEL=1` and related OTEL settings to NemoClaw onboarding |
| `openclaw_otel_endpoint` | string | `"http://host.openshell.internal:4318"` | No | OTLP/HTTP endpoint passed as `NEMOCLAW_OPENCLAW_OTEL_ENDPOINT`. The default points OpenShell sandbox traffic back to the collector started by this task |
| `openclaw_otel_service_name` | string | `"openclaw-gateway"` | No | Service name passed as `NEMOCLAW_OPENCLAW_OTEL_SERVICE_NAME` |
| `openclaw_otel_sample_rate` | number | `1.0` | No | Trace sample rate passed as `NEMOCLAW_OPENCLAW_OTEL_SAMPLE_RATE`; must be between `0.0` and `1.0` |
| `openclaw_otel_output_dir` | string | `"~/.dante/nemoclaw/otel"` | No | Remote directory mounted into the task-managed collector and archived by `archive-nemoclaw-run`; contains the trace file, collector metrics, and collector startup log |
| `openclaw_otel_collector_image` | string | `"otel/opentelemetry-collector-contrib:latest"` | No | OpenTelemetry Collector Contrib image used for the file exporter |
| `openclaw_otel_collector_container_name` | string | `"openclaw-otel-collector"` | No | Docker container name used for the task-managed collector |
| `openclaw_otel_listen_host` | string | `"0.0.0.0"` | No | Host interface where the OTLP/HTTP collector is published |
| `openclaw_otel_listen_port` | integer | `4318` | No | Host TCP port published to the OTLP/HTTP receiver inside the collector. Startup fails if the collector exits or the listener is not reachable from the host |
| `openclaw_otel_traces_file` | string | `"openclaw-traces.jsonl"` | No | File name under `openclaw_otel_output_dir` where the collector writes OpenClaw OTLP trace exports |
| `openclaw_otel_pull_image` | boolean | `true` | No | If true, pull the configured OTEL collector image before starting the container |
| `openclaw_cli_admin_policy` | string | `manual` | No | `manual` waits for operator-reviewed CLI grants. `managed-local-cli` authorizes native approval of the exact required `operator.admin` request for the sandbox primary CLI after verifying its device ID and public key. Generated workspaces explicitly select `managed-local-cli`. Browser, unrelated-device, and unexpected-scope requests are excluded. |
| `openclaw_restart_approval_timeout_seconds` | integer | `300` | No | Maximum wait for a pending native restart scope upgrade. Range: `0`–`300`; `0` disables waiting. Manual mode retries every 5 seconds without granting access. |
| `openclaw_provider_timeout_seconds` | integer | `300` | No | Timeout written to OpenClaw's generated inference provider config after install. Keep this above the cold-start latency of slow local or self-hosted providers |
| `openclaw_context_window` | integer | `0` | No | Effective inference model context limit. Set this to the serving runtime's `max_model_len`, for example `65536`, so OpenClaw compacts before exceeding the backend limit. Zero preserves the installed setting |
| `public_dashboard_forward` | boolean | `false` | No | Legacy escape hatch. If true, pass the host dashboard origin into the upstream installer and record a host-facing dashboard URL for `validate-nemoclaw`. The preferred path is the Dante Visualizer proxy, which does not require the OpenClaw dashboard to bind `0.0.0.0` |
| `agent_name` | string | `"openclaw"` | No | Agent runtime passed to the installer as `NEMOCLAW_AGENT`. Leave unset or use `openclaw` for the default OpenClaw path; use `hermes` only when intentionally onboarding the Hermes agent |
| `hermes_dashboard_enabled` | boolean | `false` | No | With `agent_name: hermes`, set `NEMOCLAW_HERMES_DASHBOARD=1` before onboarding so NemoClaw builds and forwards the native Hermes dashboard |
| `hermes_dashboard_port` | integer | `9119` | No | Port passed as `NEMOCLAW_HERMES_DASHBOARD_PORT` when the native Hermes dashboard is enabled |
| `hermes_dashboard_tui` | boolean | `false` | No | With `agent_name: hermes`, set `NEMOCLAW_HERMES_DASHBOARD_TUI=1` before onboarding |

`NVIDIA_API_KEY` is required for non-interactive NVIDIA Endpoints onboarding when `inference_provider` is `nvidia` or `routed`. This secret is intentionally environment-only and is not a provider YAML parameter.

Each run writes `~/.dante/nemoclaw/deploy-nemoclaw-metrics.json` on the remote host and publishes matching scalar metrics into Dante's report `stats.json`. The deploy artifact records installer inputs, selected dashboard port, whether the upstream installer said the dashboard was healthy, and failure artifact paths when the upstream install fails.

When the Visualizer OpenClaw proxy is enabled, `deploy-nemoclaw` publishes the dashboard as a Visualizer proxy URL:

```text
http://<visualizer-host>:<visualizer-port>/proxy/openclaw/#token=<openclaw-token>
```

The Visualizer proxy target is declared in `global.visualizer.openclaw_proxy.local_host` and `local_port`. `connect-nemoclaw-vm` should forward that local port to the target host's OpenClaw dashboard port. The token stays in the browser fragment and is not sent to the Visualizer proxy handler. Workspaces can also keep `global.visualizer.hermes_proxy` configured for the NemoHermes path; Dante publishes only the link matching the selected agent runtime.

When this proxy is enabled, `deploy-nemoclaw` also adds the Visualizer browser origin, such as `http://127.0.0.1:8888`, and its loopback alias to `gateway.controlUi.allowedOrigins` in the generated OpenClaw config. This keeps OpenClaw's origin check enabled while allowing the dashboard to be opened through the Dante Visualizer proxy.

The same `connect-nemoclaw-vm` task can also carry private inference endpoints for operator access. The runtime containers publish on `0.0.0.0` for OpenShell sandbox reachability, but the SSH forwards can still target remote `127.0.0.1:11434` for Ollama and `127.0.0.1:8000` for vLLM or NIM.

## Examples

### Basic SSH Host Deployment

```yaml
tasks:
  deploy-openshell:
    openshell_version: "v0.0.39"

  deploy-nemoclaw:
    sandbox_name: "nemoclaw"
    nemoclaw_credentials_file: ".nemoclaw_env"

  validate-nemoclaw:
    sandbox_name: "nemoclaw"
    nemoclaw_credentials_file: ".nemoclaw_env"

workflows:
  deploy:
    - name: deploy-openshell
    - name: deploy-nemoclaw
    - name: validate-nemoclaw
```

### Install NemoClaw Against Local Ollama

Run `deploy-ollama` before `deploy-nemoclaw`, set `inference_provider: "ollama"`, and set `inference_model` to the model name NemoClaw should request.

```yaml
tasks:
  deploy-openshell:
    openshell_version: "v0.0.39"

  deploy-ollama:
    listen_host: "127.0.0.1"
    port: 11434
    preload_models:
      - "nemotron-3-nano:30b"

  deploy-nemoclaw:
    sandbox_name: "nemoclaw"
    inference_provider: "ollama"
    inference_model: "nemotron-3-nano:30b"
    inference_endpoint_url: "http://127.0.0.1:11434"
    openclaw_provider_timeout_seconds: 300

  validate-nemoclaw:
    sandbox_name: "nemoclaw"

workflows:
  deploy-nemoclaw-with-ollama:
    - name: deploy-openshell
    - name: deploy-ollama
    - name: deploy-nemoclaw
    - name: validate-nemoclaw
```

### Install NemoClaw Against Local vLLM

Run `deploy-vllm` before `deploy-nemoclaw`, set `inference_provider: "vllm"`, set `inference_endpoint_url` to `http://host.openshell.internal:8000/v1`, and set `inference_model` to the model name NemoClaw should request. Dante patches the cloned NemoClaw `local-inference` policy preset so the OpenShell sandbox can reach that host endpoint.

```yaml
tasks:
  deploy-openshell:
    openshell_version: "v0.0.39"

  deploy-vllm:
    listen_host: "0.0.0.0"
    port: 8000
    vllm_args:
      model: "nvidia/NVIDIA-Nemotron-Nano-9B-v2"
      served_model_name: "nvidia/NVIDIA-Nemotron-Nano-9B-v2"
      tensor_parallel_size: 1
      trust_remote_code: true
      gpu_memory_utilization: 0.80
      max_model_len: 8192
      max_num_seqs: 8
      max_num_batched_tokens: 4096
      enable_chunked_prefill: true
      enable_prefix_caching: true

  deploy-nemoclaw:
    sandbox_name: "nemoclaw"
    inference_provider: "vllm"
    inference_model: "nvidia/NVIDIA-Nemotron-Nano-9B-v2"
    inference_endpoint_url: "http://host.openshell.internal:8000/v1"
    openclaw_context_window: 8192

  validate-nemoclaw:
    sandbox_name: "nemoclaw"

workflows:
  deploy-nemoclaw-with-vllm:
    - name: deploy-openshell
    - name: deploy-vllm
    - name: deploy-nemoclaw
    - name: validate-nemoclaw
```

### Install NemoClaw Against Local NIM

Run `deploy-nim` before `deploy-nemoclaw`, set `inference_provider: "nim"`, set `inference_endpoint_url` to `http://host.openshell.internal:8000/v1`, and set `inference_model` to the model name NemoClaw should request. Dante patches the cloned NemoClaw `local-inference` policy preset so `host.openshell.internal:8000` is included, then passes the configured `policy_presets` list to non-interactive onboarding. The host-facing `deploy-nim.openai_base_url` remains loopback-scoped for host-side checks, AIPerf, and SSH forwards.

For OpenClaw-backed deployments, Dante enables OpenClaw's OpenAI-compatible HTTP API by setting `gateway.http.endpoints.chatCompletions.enabled: true` in the generated OpenClaw config and restarting the sandbox gateway. This makes `/v1/models` and `/v1/chat/completions` available on the OpenClaw gateway port for `validate-nemoclaw`, AIPerf agent targets, and operator smoke tests.

For NIM-backed OpenAI-compatible chat models, Dante also patches the generated OpenClaw model metadata to set `compat.supportsTools: false`, patches OpenClaw's bundled OpenAI-compatible provider to omit `tools` when the tool list is empty, and restarts the sandbox gateway so the patched provider code is loaded. This is scoped to `inference_provider: "nim"` and prevents NIM images that do not accept OpenClaw tool payloads from rejecting requests with either a multi-tool payload or `tools: []`. Ollama and vLLM deployments are not changed by this compatibility patch.

For these chat-only NIM models, Dante removes the generated `bundle-mcp` entry from `tools.alsoAllow`. Current OpenClaw otherwise treats it as an explicit tool requirement and rejects the request before inference because the model does not support tools. Other tool settings and operator allowlists are preserved; an explicit requirement for another tool still needs to be reconciled with the selected model.

```yaml
tasks:
  deploy-openshell:
    openshell_version: "v0.0.39"

  deploy-nim:
    image: "nvcr.io/nim/nvidia/nvidia-nemotron-nano-9b-v2-dgx-spark:1.0.0-variant"
    model_name: "nvidia/nvidia-nemotron-nano-9b-v2"
    nim_served_model_name: "nvidia/nvidia-nemotron-nano-9b-v2"
    listen_host: "0.0.0.0"
    port: 8000
    use_gpus: true
    shm_size: "16g"

  deploy-nemoclaw:
    sandbox_name: "nemoclaw"
    inference_provider: "nim"
    inference_model: "nvidia/nvidia-nemotron-nano-9b-v2"
    inference_endpoint_url: "http://host.openshell.internal:8000/v1"

  validate-nemoclaw:
    sandbox_name: "nemoclaw"

workflows:
  deploy-nemoclaw-with-nim:
    - name: deploy-openshell
    - name: deploy-nim
    - name: deploy-nemoclaw
    - name: validate-nemoclaw
```

### Deploy Without Dante Post-Validation

Use the raw deploy task by itself when you need to tell whether the upstream NemoClaw install flow succeeds before running Dante validation.

```yaml
workflows:
  raw-nemoclaw-install:
    - name: deploy-openshell
    - name: deploy-nemoclaw
```

## How It Works

1. Opens an SSH connection to the host using task-level or top-level SSH settings
2. Saves a backup copy of `/etc/docker/daemon.json` when present
3. Records whether the target user was already in the `docker` group
4. Installs host prerequisites such as `git`, `curl`, `ca-certificates`, and `openssh-client`
5. Fetches the selected ref into the reusable NemoClaw checkout in `/var/lib/dante/nemoclaw`
6. Applies Dante policy preset overrides to the cloned NemoClaw checkout when the sandbox-facing local inference proxy is enabled
7. Runs `scripts/setup-spark.sh` under `sudo` when the checked-out ref includes that helper
8. Writes provider credentials from `nemoclaw_credentials_file` into NemoClaw and OpenClaw credential stores when configured
9. Runs `install.sh` in non-interactive mode with the configured inference provider, onboarding session mode, `NEMOCLAW_POLICY_PRESETS`, and OpenClaw OTEL environment when enabled
10. Enables OpenClaw's OpenAI-compatible HTTP API and restarts the sandbox gateway when the generated config changes
11. Converges the generated OpenClaw inference provider config to the Dante model, endpoint, preferred API, and provider timeout, then restarts the sandbox gateway when the config changes
12. For NIM-backed OpenClaw configs, marks the generated model as not tool-capable, removes empty tool arrays from OpenAI-compatible provider calls, and restarts the sandbox gateway so NIM receives plain chat-completion requests when required
13. Prints the captured installer log, detects the dashboard port from that log, writes `deploy.env`, and writes deploy metrics

## Dashboard Access

The raw deploy task records the selected dashboard port and intended dashboard URL, but it does not create or validate a persistent dashboard forward. Run `validate-nemoclaw` after deploy to refresh the OpenClaw gateway inside the sandbox, create the local or public dashboard forward, and verify the OpenClaw control APIs.

## Prerequisites

- The SSH user must be allowed to run `sudo`; passwordless sudo works, or set `sudo_password` / `SSH_PASSWORD`
- OpenShell must be installed where NemoClaw expects it when the selected NemoClaw ref requires a specific OpenShell version; use `deploy-openshell` for that
- The target host must have outbound network access to GitHub, npm, and NemoClaw/OpenShell assets
- Export the workspace `.env` file so `NVIDIA_API_KEY`, `SSH_USER`, `SSH_PASSWORD`, and `NEMOCLAW_SUDO_PASSWORD` are available to Dante
- Create `.nemoclaw_env` when you want provider credentials written into both NemoClaw and OpenClaw credential stores

## Run

Configure runtime behavior in the workspace YAML: `global.block_on_exit: always`
and `global.visualizer.enabled: true`. Container examples use Visualizer host
`0.0.0.0` and port `8888`, published only on host loopback. Match both published
ports to the selected YAML if its port differs. The runner remains available
after completion for report inspection; stop it explicitly when finished.

From `src/dante`:

```bash
set -a && source "$HOME/nemoclaw_workspace/.env" && set +a
go run . execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --task deploy-nemoclaw
```

Containerized run from the repository root:

```bash
docker run --rm \
  --name dante-local-run \
  --publish 127.0.0.1:8888:8888 \
  --env-file "$HOME/nemoclaw_workspace/.env" \
  --env-file "$HOME/nemoclaw_workspace/.nemoclaw_env" \
  -v "$HOME/nemoclaw_workspace:/workspace" \
  dante-local-run \
  execute --workspace /workspace --config dante-ollama-nemoclaw.yaml --workflow deploy-nemoclaw-with-ollama
```

To resume the latest failed or interrupted NemoClaw workflow after fixing the
issue, rerun the same workspace, config, and workflow with `--resume`. Dante
selects the latest compatible incomplete `reports/<run-id>/` folder, restores
the successful boundary checkpoint before the failed task, and preserves the
same report ID:

```bash
docker run --rm \
  --name dante-local-run \
  --publish 127.0.0.1:8888:8888 \
  --env-file "$HOME/nemoclaw_workspace/.env" \
  --env-file "$HOME/nemoclaw_workspace/.nemoclaw_env" \
  -v "$HOME/nemoclaw_workspace:/workspace" \
  dante-local-run \
  execute --workspace /workspace --config dante-ollama-nemoclaw.yaml --workflow deploy-nemoclaw-with-ollama --resume
```

SSH forwards opened by `connect-nemoclaw-vm` belong to the Dante process. A
replacement runner loses those listeners even though the checkpoint restores
their task results. Plain `--resume` retries the recorded task; it does not
recreate completed forwards. Retrying a later checkpoint therefore requires
externally re-established tunnels in the new runner's network namespace.

To recreate the forwards, replace `--resume` in the command above with
`--resume-report <run-id> --resume-from connect-nemoclaw-vm`. This reruns the
connect task and **every following task**. In the all-provider workflow it
restarts all provider passes from the first provider, including passes that
previously succeeded; it does not reconnect and then jump to the failed task.

Use `--resume-report <run-id>` for exact report selection. Add
`--resume-from <task>` to rewind to an earlier task, or `<task>#2` when the task
name occurs more than once. The task is rerun from its beginning and must be
idempotent.

`archive-nemoclaw-run` automatically generates the analysis during the workflow:

```text
reports/<run-id>/analysis/
  manifest.json
  perf-summary.html
  perf-summary.json
  passes/<snapshot-id>.json
```

The Visualizer `Analysis` tab displays this DANTE-generated report. No AI agent,
manual HTML generation, or relaunch is needed to complete it. Existing reports
can be viewed with `dante visualize`. See
[Archive NemoClaw Run](archive-nemoclaw-run.md#automatic-analysis) for the report
format and validity rules. The analysis captures archive-time evidence; final
workflow and cleanup outcomes remain in `engine/report.json`.

## Verify

Use `validate-nemoclaw` for Dante-owned validation:

```bash
go run . execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --task validate-nemoclaw
```

Manual raw-install checks:

```bash
ssh <ssh-user>@nemoclaw-host.example.internal 'openshell sandbox list'
ssh <ssh-user>@nemoclaw-host.example.internal 'test -f ~/.dante/nemoclaw/deploy.env'
ssh <ssh-user>@nemoclaw-host.example.internal 'nemoclaw nemoclaw status'
```

## Related Tasks

- `deploy-openshell` - Installs OpenShell binaries where NemoClaw expects them
- `validate-nemoclaw` - Runs Dante-owned post-install validation after raw deploy
- `agent-eval` - Runs deterministic task-efficacy checks through OpenClaw or a direct provider endpoint
- `destroy-nemoclaw` - Removes the NemoClaw install and restores task-managed host state
- `destroy-openshell` - Removes OpenShell binaries installed by Dante
- `deploy-ollama` - Runs Ollama as a local provider that NemoClaw can use during onboarding
- `deploy-vllm` - Runs vLLM as a local OpenAI-compatible provider that NemoClaw can use during onboarding
- `deploy-nim` - Runs NVIDIA NIM as a local OpenAI-compatible provider that NemoClaw can use during onboarding
- `provision-nemoclaw-vm` - Provisions an AWS GPU VM that can be used as the NemoClaw host

### Docker configuration reload

DANTE applies its `default-runtime: runc` repair with a validated Docker configuration reload and waits for the runtime to become active. Running containers remain running. An unchanged configuration needs no reload. Reload failures fail the task; DANTE does not fall back to restarting Docker. This applies to DANTE's runtime repair; separately invoked upstream setup scripts retain their own host preparation behavior.

OpenClaw configuration updates use the NemoClaw native gateway restart command, which coordinates the supervisor handoff and waits for readiness. DANTE does not terminate gateway processes directly.

For source-branch installs, DANTE aligns the upstream rebuild image-catalog lookup with the verified installed source revision. Upstream versions that already implement this resolution are preserved without patching. Managed-image contract and digest validation remain required.

DANTE batches OpenClaw configuration changes before requesting one native restart and waits for `/readyz` before proceeding.

## Troubleshooting

### Gateway restart requests an administrative scope upgrade

Current upstream OpenClaw can reject its native restart with `scope upgrade
pending approval` and a `requestId`. NemoClaw's general pairing policy settles
only pairing, read, and write scopes.

Generated DANTE workspaces explicitly set
`openclaw_cli_admin_policy: "managed-local-cli"` for unattended deployment.
Running this policy authorizes the required `operator.admin` upgrade for the
primary CLI inside the managed sandbox. DANTE verifies its device ID and public
key against local sandbox identity state, checks the pending operator CLI role
and scope, and uses native approval for that exact request ID. Approval metadata
is logged without credentials. Browser devices, unrelated identities, and
unexpected scopes are excluded. Destroy removes identity and pairing state;
redeploy verifies the replacement CLI identity before granting access again.
The policy applies only to OpenClaw gateway lifecycle operations.

```yaml
tasks:
  deploy-nemoclaw:
    openclaw_cli_admin_policy: "managed-local-cli"
```

The task default remains `manual` for configurations that omit this setting.
The following recovery procedure applies to manual mode: a local CLI admin
request requires explicit operator review, and retrying the restart grants no
scope. DANTE waits up to `openclaw_restart_approval_timeout_seconds`
(default `300`, maximum `300`) and retries that exact pending-approval failure
every 5 seconds so an operator can approve the verified request while the same
deploy task remains active. Set `0` to fail immediately. Other restart failures
fail immediately.

For a root-owned NemoClaw installation on Spark, SSH to the target host and use
the same sandbox name as the failed deployment. The following helper invokes
the native CLI with the root OpenShell session and sandbox user's home:

```bash
SANDBOX_NAME=nemoclaw
openclaw_native() {
  sudo -n env XDG_RUNTIME_DIR=/run/user/0 \
    DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/0/bus \
    openshell sandbox exec --name "$SANDBOX_NAME" -- env HOME=/sandbox \
    env -u OPENCLAW_HOME -u OPENCLAW_STATE_DIR -u OPENCLAW_CONFIG_PATH \
    openclaw "$@" </dev/null
}

openclaw_native devices list --json | python3 -c '
import json, sys
text = sys.stdin.read()
data = json.loads(text[text.index("{"):])
fields = ("requestId", "deviceId", "clientId", "clientMode", "requestedScopes", "scopes")
print(json.dumps([{key: item.get(key) for key in fields}
                  for item in data.get("pending", [])], indent=2))
'
```

Match the exact `requestId` from the failed restart. Verify its device identity
belongs to the local CLI that issued that command, its client and mode are the
expected CLI values, and its requested scope is the administrative operation
you intend. A matching client label alone does not establish device ownership.
The filtered listing above excludes tokens and private keys.

Only after that review and explicit operator approval, approve that specific
request and retry the native restart:

```bash
openclaw_native devices approve '<reviewed-request-id>' --json >/dev/null
openclaw_native gateway restart --safe --skip-deferral --json
```

Do not use `--latest`, bulk approvals, or disabled authentication to clear this
failure. If the request ID changes, inspect the new request before approving
it. While DANTE is waiting, approve the reviewed request and let its next
restart attempt complete; no installer rerun is needed. A fresh onboarding or
sandbox rebuild intentionally excludes machine-local identity and pairing state,
so it can create a different local CLI device and a new approval request. If the
wait expired, inspect the current sandbox and request before choosing the retry
boundary; follow the resume guidance above if the runner was replaced.

## Reusable downloads

The host installer receives `npm_config_cache`, `PIP_CACHE_DIR` and `UV_CACHE_DIR`
pointing to root-only subdirectories of `/var/cache/dante/nemoclaw`. These are package
download caches, separate from credentials, pairing state and generated application
configuration. Normal destroy retains these downloads and Docker images; `purge_cache`
on the destroy task removes the dedicated downloads, checkout and agent images.
Upstream installer integrity/audit checks remain enabled. Mutable refs/tags may still
fetch updates, and sandbox dependency reuse follows Docker's build cache validity rules.
See [destroy-nemoclaw](destroy-nemoclaw.md#cache-lifecycle) for the exact cleanup boundary.

## Host Reboot Recovery

DANTE installs a sandbox-scoped `dante-nemoclaw-<name-hash>.service` by default.
Docker starts on boot; Ollama, vLLM, NIM and the OpenClaw OTEL collector use
`unless-stopped`. The OpenShell gateway uses its upstream user service with
root lingering. DANTE supervises its inference proxy with a separate systemd
service and keeps the NemoClaw checkout at `/var/lib/dante/nemoclaw`, so CLI
wrappers do not break when `/tmp` is cleared.

After Docker and the user manager start, DANTE invokes `nemoclaw sandbox start`
for the configured sandbox. NemoClaw performs its identity, readiness, agent and
forward recovery checks. DANTE does not change OpenShell-owned sandbox restart
policies, rerun onboarding, or recreate pairing credentials. A failed boot
attempt retries after 15 seconds; each attempt is bounded to 10 minutes.
This is DANTE-managed orchestration of the native lifecycle commands, not an
upstream guarantee of unattended reboot recovery.

`destroy-nemoclaw` disables and removes these exact owned services before
removing the sandbox or restoring lingering. Destroyed workloads cannot return
on reboot. To keep a sandbox deliberately stopped across reboot without destroying
it, disable its `dante-nemoclaw-<name-hash>.service`. Inference containers stopped
explicitly remain stopped under `unless-stopped`; transient AIPerf containers
are never restarted. A pre-existing host Ollama service is disabled while the
Docker Ollama workload owns the port; its prior enablement is restored on destroy.

A Mac-hosted DANTE Visualizer is outside the Spark boot lifecycle. Its SSH client
reconnects when Spark returns, but restarting the Mac or its runner requires
starting DANTE again. The demo-all workflow destroys each provider after its
pass and ends with no deployed agent; use a provider deploy workflow to leave
services running.

For an explicit reboot test, set:

```yaml
tasks:
  deploy-nemoclaw:
    boot_recovery: true
  validate-nemoclaw:
    reboot_before_validation: true
    reboot_timeout_seconds: 1800
```

Validation first requires a changed boot ID and a successful boot-service receipt
for that boot, before executing any normal validation recovery commands. Inspect
`journalctl -u dante-nemoclaw-<name-hash>.service` for recovery failures.

GPU provider containers explicitly include NVIDIA device nodes in their Docker configuration. This preserves GPU access when systemd reloads service units; relying only on the legacy NVIDIA runtime hook can lose its device cgroup permissions. See [NVIDIA Container Toolkit troubleshooting](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/troubleshooting.html#containers-losing-access-to-gpus-with-error-failed-to-initialize-nvml-unknown-error).
