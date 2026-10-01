# Deploy NemoHermes

The default NemoClaw source ref is `main`. Each deploy installs from the selected
checkout and logs its resolved commit; the remote `deploy.env` state records
`NEMOCLAW_REPO_REF` and `NEMOCLAW_SOURCE_REVISION`.

For current upstream releases on systemd hosts, DANTE prepares the root user
manager and supplies its session-bus environment to the root-owned installer.
Root lingering is enabled when needed and recorded in
`state_dir/root-linger.added` so teardown can restore the previous setting.

## Overview

The `deploy-nemohermes` task installs and onboards NemoHermes on an SSH-reachable host.

Use this task in workflows where NemoHermes replaces the normal `deploy-nemoclaw` step. The task can still inherit host details from `ssh` or `provision-nemoclaw-vm`, but provider workflows should configure the task explicitly so it can run independently.

By default, the task runs the normal NemoClaw installer/onboard flow with the Hermes agent selected through `NEMOCLAW_AGENT=hermes`. Configure its repository, provider, model, endpoint, and installer fields independently from `deploy-nemoclaw`. If the target uses a different install/deploy command, set `deploy_command`; custom commands do not require the `nemoclaw` CLI to be present first.

Unlike the OpenClaw deploy path, the default Hermes path does not publish an OpenClaw dashboard link. It sets `NEMOCLAW_AGENT=hermes`, `NEMOCLAW_HERMES_DASHBOARD=1`, and `NEMOCLAW_HERMES_DASHBOARD_PORT` before onboarding so NemoClaw rebuilds the sandbox with the optional native Hermes dashboard enabled. Keep `global.visualizer.openclaw_proxy` and `global.visualizer.hermes_proxy` configured together; `validate-nemoclaw` checks the native Hermes dashboard forward and publishes the Hermes dashboard proxy link only for Hermes runs.

## Configuration

```yaml
tasks:
  deploy-nemohermes:
    sandbox_name: "nemoclaw"
    nemoclaw_repo_ref: "main"
    inference_provider: "ollama"
    inference_model: "nemotron-3-nano:30b"
    inference_endpoint_url: "http://host.openshell.internal:11434"
    deployment_name: "nemohermes"
    config_path: "/home/ubuntu/nemohermes.yaml"

workflows:
  deploy-nemohermes-with-ollama:
    - name: deploy-ollama
    - name: connect-nemoclaw-vm
    - name: deploy-nemohermes
    - name: validate-nemoclaw
    - name: agent-eval
    - name: aiperf
    - name: archive-nemoclaw-run
```

Custom command example:

```yaml
tasks:
  deploy-nemohermes:
    sandbox_name: "nemoclaw"
    deployment_name: "nemohermes"
    deploy_command: "NEMOCLAW_AGENT=hermes nemohermes onboard --name \"$SANDBOX_NAME\" --non-interactive --yes --yes-i-accept-third-party-software"
```

The custom command runs on the remote host and can reference `SANDBOX_NAME`, `NEMOHERMES_DEPLOYMENT_NAME`, `NEMOHERMES_CONFIG_PATH`, and `STATE_DIR`.

Generated hosted provider workflows do not need a local runtime deploy task. They currently target NVIDIA-hosted inference with `inference_provider: "nvidia"` and `NVIDIA_API_KEY`. Use `deploy-nvidia-hosted-hermes` for the Hermes path. Use `inference_provider: "custom"` with `inference_endpoint_url`, `inference_model`, `inference_preferred_api: "openai-completions"`, and `COMPATIBLE_API_KEY` for other OpenAI-compatible hosted endpoints when those are intentionally added.

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, skip the task |
| `hostname` | string | `""` | No | Optional task-level override for the NemoClaw host. If omitted, the task falls back to `ssh.ip_address` or `provision-nemoclaw-vm` results |
| `user` | string | `""` | No | Optional task-level override for the SSH username. If omitted, the task falls back to `ssh.user` |
| `sudo_password` | string | `""` | No | Optional password used for `sudo`. If omitted, the task falls back to `ssh.password` |
| `repo_url` | string | `"https://github.com/NVIDIA/NemoClaw.git"` | No | Git URL used to clone NemoClaw before onboarding the Hermes agent |
| `nemoclaw_repo_ref` | string | `"main"` | No | Git branch, tag, or commit to checkout after cloning NemoClaw |
| `nemoclaw_credentials_file` | string | `""` | No | Optional workspace-local env file containing provider credentials |
| `boot_recovery` | boolean | `true` | No | Install DANTE boot recovery on Linux systemd hosts; use native sandbox start to restore agent processes and loopback forwards after reboot |
| `install_dir` | string | `"/var/lib/dante/nemoclaw"` | No | Remote directory where the NemoClaw repository is cloned |
| `state_dir` | string | `"~/.dante/nemoclaw"` | No | Remote directory used to store NemoHermes task state and metrics |
| `sandbox_name` | string | `""` | No | NemoHermes/NemoClaw sandbox name. If omitted, the task uses `nemoclaw` |
| `deployment_name` | string | `"nemohermes"` | No | Logical NemoHermes deployment name recorded in task results |
| `config_path` | string | `""` | No | Optional remote NemoHermes configuration path available to a custom `deploy_command` |
| `deploy_command` | string | `""` | No | Optional shell command executed on the remote host instead of the default NemoClaw installer flow |
| `sandbox_gpu` | boolean | `true` | No | Enable or disable GPU passthrough inside the sandbox |
| `policy_answer` | string | `""` | No | Policy prompt answer for non-interactive onboarding |
| `policy_presets` | string | `"local-inference,npm,pypi,brew,github,huggingface,brave,weather,public-reference,slack,discord,telegram,wechat,whatsapp,jira,outlook,openclaw-pricing,openclaw-diagnostics-otel-local"` | No | Comma-separated presets passed as `NEMOCLAW_POLICY_PRESETS` during non-interactive onboarding. Set `policy_answer: skip` to disable policy preset application |
| `install_timeout_seconds` | integer | `1200` | No | Maximum seconds to wait for the installer |
| `onboard_session_mode` | string | `"auto"` | No | How to handle previous onboarding sessions: `auto`, `fresh`, `resume`, or `none` |
| `inference_provider` | string | `"nvidia"` | No | Inference provider used for NemoHermes onboarding. Supported values include `auto`, `nvidia`, `ollama`, `vllm`, `native-vllm`, `custom`, `routed`, `nim`, and `install-vllm` |
| `inference_model` | string | `""` | No | Model ID or tag passed to NemoHermes |
| `inference_endpoint_url` | string | `""` | No | Endpoint URL passed to NemoHermes. Standard local runtime workspaces use `host.openshell.internal` endpoints for OpenShell sandbox reachability |
| `inference_preferred_api` | string | `""` | No | Preferred OpenAI-compatible API mode |
| `compatible_api_key` | string | `"dummy"` | No | API key for custom OpenAI-compatible local endpoints |
| `ollama_require_tools` | boolean | `true` | No | With `inference_provider: "ollama"`, pass `NEMOCLAW_OLLAMA_REQUIRE_TOOLS=0` when false so NemoClaw can onboard chat-capable Ollama models that do not satisfy the strict structured tool-call probe |
| `inference_proxy_enabled` | boolean | `true` | No | Enables the VM-local proxy fallback for loopback-bound vLLM/NIM endpoints. Wildcard-bound local runtimes use the direct host endpoint instead. The delegated NemoClaw installer flow patches the cloned `local-inference` policy preset for either path |
| `inference_proxy_host` | string | `"host.openshell.internal"` | No | Host name used inside OpenShell for direct local inference endpoints and proxy fallback endpoints |
| `inference_proxy_bind_host` | string | `"0.0.0.0"` | No | Host interface for the Dante-managed proxy fallback |
| `inference_proxy_port` | integer | `0` | No | Optional fixed port for the Dante-managed proxy |
| `public_dashboard_forward` | boolean | `false` | No | Legacy forwarding flag passed through the shared installer path. Hermes publishes its dashboard through `global.visualizer.hermes_proxy`, not the OpenClaw dashboard link |
| `hermes_dashboard_enabled` | boolean | `true` | No | Set `NEMOCLAW_HERMES_DASHBOARD=1` before NemoHermes onboarding so the native Hermes dashboard is built and forwarded |
| `hermes_dashboard_port` | integer | `9119` | No | Port passed as `NEMOCLAW_HERMES_DASHBOARD_PORT` and later used by `validate-nemoclaw` as the VM-local native dashboard forward |
| `hermes_dashboard_tui` | boolean | `false` | No | Set `NEMOCLAW_HERMES_DASHBOARD_TUI=1` before NemoHermes onboarding |

`NVIDIA_API_KEY` is the environment-only secret for NVIDIA-hosted provider workflows and is not a provider YAML parameter.

## Results

| Result | Type | Description |
|--------|------|-------------|
| `hostname` | string | Hostname or IP used for SSH |
| `user` | string | SSH user used for deployment |
| `state_dir` | string | Remote NemoClaw state directory |
| `sandbox_name` | string | NemoClaw sandbox used for deployment |
| `deployment_name` | string | NemoHermes deployment name |
| `command` | string | Installer form or custom command used on the remote host |
| `metrics` | string | Remote metrics JSON path |

## Run

```bash
go run ./src/dante execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemohermes.yaml --task deploy-nemohermes
```

## Related Tasks

- `destroy-nemohermes` - Removes the NemoHermes deployment
- `deploy-nemoclaw` - Alternate workflow path for deploying NemoClaw/OpenClaw instead of NemoHermes
- `agent-eval` - Runs deterministic task-efficacy checks through the Hermes endpoint
- `destroy-nemoclaw` - Removes the base NemoClaw installation
