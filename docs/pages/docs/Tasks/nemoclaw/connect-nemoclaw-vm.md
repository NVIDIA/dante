# Connect NemoClaw VM

## Overview

The `connect-nemoclaw-vm` task opens one or more Dante-owned SSH local forwards to an SSH-reachable NemoClaw host. The forwards remain alive for the lifetime of the Dante process and are intended for local services that other Dante components consume through `127.0.0.1`.

Use this task before `deploy-nemoclaw` or `validate-nemoclaw` when the Visualizer should proxy the OpenClaw dashboard or NemoHermes dashboard instead of exposing agent ports directly on the target host. The same task can also forward private inference endpoints, such as Ollama on `11434` and vLLM or NIM on `8000`, without changing the ports that NemoClaw sees on the remote host.

## Resuming after runner replacement

SSH forwards opened by `connect-nemoclaw-vm` belong to the Dante process. A
replacement runner loses those listeners even though the checkpoint restores
their task results. Plain `--resume` retries the recorded task; it does not
recreate completed forwards. Retrying a later checkpoint therefore requires
externally re-established tunnels in the new runner's network namespace.

To recreate the forwards with Dante, rewind to the connect task:

```bash
run_dante dante-ollama-nemoclaw.yaml deploy-nemoclaw-with-ollama \
  --resume-report <run-id> --resume-from connect-nemoclaw-vm
```

This reruns `connect-nemoclaw-vm` and **every subsequent task**, including
successful deployment and validation tasks. For `deploy-nemoclaw-all`, it
restarts all provider passes from the first provider; it does not jump back to
the later failed task after reconnecting. Review that replay before running it.

The `run_dante` command above is the generated workspace README helper. Use
the same workspace and provider configuration as the original run.

## Configuration

The `connect-nemoclaw-vm` task configuration is defined under `tasks.connect-nemoclaw-vm` in a provider YAML file.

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

ssh:
  ip_address: "nemoclaw-host.example.internal"
  user: "ubuntu"

tasks:
  connect-nemoclaw-vm:
    connect_timeout_seconds: 300
    retry_interval_seconds: 5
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

workflows:
  deploy-nemoclaw-with-vllm:
    - name: connect-nemoclaw-vm
    - name: deploy-vllm
    - name: deploy-nemoclaw
    - name: validate-nemoclaw
```

When `ssh.ip_address` is blank and the workflow runs `provision-nemoclaw-vm` before `connect-nemoclaw-vm`, the task uses the provision result host. Otherwise set `ssh.ip_address` or `tasks.connect-nemoclaw-vm.hostname`.

## Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, skip the task |
| `hostname` | string | `""` | No | Optional task-level override for the NemoClaw host. If omitted, the task falls back to `ssh.ip_address` or a preceding `provision-nemoclaw-vm` result |
| `user` | string | `""` | No | Optional task-level override for the SSH username. If omitted, the task falls back to `ssh.user` |
| `connect_timeout_seconds` | integer | `300` | No | Maximum seconds to keep retrying SSH connection setup before failing the task |
| `retry_interval_seconds` | integer | `5` | No | Seconds between SSH connection setup retries |
| `forwards` | list | `[]` | Yes | List of SSH local forwards to create |

### Forward Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `name` | string | `""` | No | Human-readable name used in task logs |
| `local` | string | `""` | Yes | Compact local listener endpoint in `host:port` form, for example `127.0.0.1:18789` |
| `remote` | string | `""` | Yes | Compact remote target endpoint in `host:port` form as seen from the NemoClaw host, for example `127.0.0.1:18789` |
| `local_host` | string | `"127.0.0.1"` | No | Legacy local address inside the Dante process/container where the forward listens. Prefer `local` |
| `local_port` | integer | `0` | No | Legacy local port inside the Dante process/container where the forward listens. Prefer `local` |
| `remote_host` | string | `"127.0.0.1"` | No | Legacy remote address as seen from the target host. Prefer `remote` |
| `remote_port` | integer | `0` | No | Legacy remote port as seen from the target host. Prefer `remote` |

## Dashboard Proxies

Use separate forwards for the OpenClaw and NemoHermes dashboards so both proxy targets can stay configured in the same workspace:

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
```

The browser URL then stays on the Visualizer origin:

```text
http://localhost:8888/proxy/openclaw/#token=<openclaw-token>
http://localhost:8888/proxy/nemohermes/
```

## Inference Endpoint Forwards

Add inference forwards when you want Dante, local diagnostics, or a developer machine to reach private model servers through the same SSH connection:

```yaml
tasks:
  connect-nemoclaw-vm:
    forwards:
      - name: "ollama-api"
        local: "127.0.0.1:11134"
        remote: "127.0.0.1:11434"
      - name: "openai-runtime-api"
        local: "127.0.0.1:18000"
        remote: "127.0.0.1:8000"
```

Ollama keeps its normal remote endpoint at `127.0.0.1:11434`. vLLM and NIM are mutually exclusive in the standard NemoClaw workflows and both expose an OpenAI-compatible endpoint on remote port `8000`, so one `openai-runtime-api` forward covers either runtime. The `local` endpoint values can be changed per workspace to avoid collisions when multiple NemoClaw runs are active from the same operator machine.

## Notes

The task uses Dante's internal SSH client and does not shell out to the `ssh` CLI. It retries SSH connection setup for each forward, enables SSH/TCP keepalives in the shared SSH package, retries remote service dials for accepted local connections, and reconnects the SSH backing connection if it drops while Dante is still running.

The SSH client and local listeners are intentionally kept open after the task returns so later tasks and the Visualizer can continue using the forwards.

The OpenClaw proxy scopes dashboard assets and its Control UI base path under the configured proxy path, preserving inline bootstrap scripts and their CSP hashes. This keeps OpenClaw assets separate from the Visualizer assets.
