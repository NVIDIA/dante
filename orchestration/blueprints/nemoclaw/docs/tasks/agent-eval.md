# Agent Eval

## Overview

The `agent-eval` task runs deterministic task-efficacy scenarios against an OpenAI-compatible endpoint and publishes quality metrics into Dante's report `stats.json`.

Use it after `deploy-nemoclaw`, `deploy-nemohermes`, or a direct provider deploy has made the target endpoint reachable from the NemoClaw host. It complements `aiperf`: `aiperf` measures synthetic latency and throughput, while `agent-eval` measures whether the endpoint completed a small real-world task correctly.

Each scenario sends a `/chat/completions` request, preserves the request and raw response, writes the final answer, and scores the answer with configured `required_facts` and `forbidden_claims`. The task records wall-clock time, streaming time-to-first-token, token usage when returned by the endpoint, response status, required facts found, missing facts, hallucination flags, and a 1-5 quality score.

By default, OpenClaw runs use:

- `base_url: "http://127.0.0.1:18789/v1"`
- `model: "openclaw/default"`
- `Authorization: "Bearer ${OPENCLAW_GATEWAY_TOKEN}"`
- `x-openclaw-agent-id: "main"`

Dante loads `${OPENCLAW_GATEWAY_TOKEN}` from remote NemoClaw state, including the `#token=` suffix in `OPENCLAW_DASHBOARD_URL` from `validate.env`.

## Configuration

The task configuration is defined under `tasks.agent-eval`.

When `ssh.ip_address` and `ssh.user` are already set, you do not need to repeat `hostname` or `user`. If the workflow includes `provision-nemoclaw-vm` before `agent-eval`, the task can also use the provisioned host result.

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, skip the task |
| `hostname` | string | `""` | No | Optional NemoClaw host override. If omitted, the task falls back to `ssh.ip_address` or a preceding `provision-nemoclaw-vm` result |
| `user` | string | `""` | No | Optional SSH user override. If omitted, the task falls back to `ssh.user` |
| `sudo_password` | string | `""` | No | Optional sudo password override kept for consistency with NemoClaw host tasks |
| `state_dir` | string | `"~/.dante/nemoclaw"` | No | Remote state directory used to read `deploy.env` and `validate.env` |
| `artifact_dir` | string | `"~/.dante/nemoclaw/agent-eval"` | No | Remote directory where requests, responses, metrics, summaries, and final reports are written |
| `agent` | string | `"openclaw"` | No | Endpoint role label. Use `openclaw`, `hermes`, or `direct` |
| `base_url` | string | agent default | No | OpenAI-compatible base URL. Defaults to OpenClaw or Hermes local API for those agent labels |
| `model` | string | `"openclaw/default"` for OpenClaw | No | Model id sent to `/chat/completions` |
| `headers` | map | OpenClaw auth headers | No | Headers sent to the endpoint. Values may reference remote state or environment variables as `${NAME}` |
| `request_body_overrides` | map | `{}` | No | JSON object fields deep-merged into every chat completion payload |
| `scenarios` | list | smoke scenario | No | Scenario prompts and deterministic rubric checks |
| `stream` | boolean | `true` | No | If true, request a streaming response and measure `time_to_first_token` |
| `fail_on_eval_failure` | boolean | `false` | No | If true, fail the task when any scenario fails its rubric |
| `timeout_seconds` | integer | `300` | No | Per-scenario HTTP timeout in seconds |
| `max_tokens` | integer | `512` | No | Default `max_tokens` sent to the endpoint |
| `temperature` | number | `0` | No | Sampling temperature sent to the endpoint |

### Scenario Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `name` | string | generated | No | Stable scenario name used in artifact paths and metrics |
| `description` | string | `""` | No | Human-readable scenario description |
| `system_prompt` | string | `""` | No | Optional system prompt prepended to this scenario |
| `prompt` | string | `""` | Yes | User prompt sent to the endpoint |
| `model` | string | task model | No | Optional model override for this scenario |
| `required_facts` | list | `[]` | No | Facts that must appear in the final answer for the scenario to pass |
| `forbidden_claims` | list | `[]` | No | Claims that must not appear in the answer; matches become `hallucination_flags` |
| `request_body_overrides` | map | `{}` | No | Scenario-level JSON fields deep-merged into this request only |
| `max_tokens` | integer | task `max_tokens` | No | Optional per-scenario output-token limit |

### Fact Check Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `name` | string | pattern | No | Stable metric label for the fact or forbidden claim |
| `pattern` | string | `""` | Yes | Substring or regular expression to find in the final answer |
| `regex` | boolean | `false` | No | If true, match `pattern` as a case-insensitive regular expression |

## Results

| Result | Type | Description |
|--------|------|-------------|
| `hostname` | string | Hostname or IP used for SSH |
| `user` | string | SSH user used for the task |
| `state_dir` | string | Remote state directory |
| `artifact_dir` | string | Remote agent-eval artifact directory |
| `agent` | string | Endpoint role label |
| `base_url` | string | OpenAI-compatible endpoint URL |
| `model` | string | Model sent to the endpoint |
| `scenario_count` | integer | Number of scenarios executed |
| `successful_runs` | integer | Number of scenarios that passed |
| `failed_runs` | integer | Number of scenarios that failed |
| `quality_score` | number | Average 1-5 rubric score across scenarios |
| `wall_clock_seconds` | number | Total measured scenario wall-clock time |
| `metrics` | string | Remote path to `metrics.json` |
| `summary` | string | Remote path to `summary.json` |
| `final_report` | string | Remote path to `final-report.md` |

Each scenario result also includes `time_to_first_token`, `turn_count`, `tool_call_count`, `prompt_tokens`, `completion_tokens`, `total_tokens`, `required_facts_found`, `missing_required_facts`, `hallucination_flags`, `final_report_path`, and `response_path`. `turn_count` is request-level today; deeper internal agent turn counts require future OpenClaw event or OTEL parsing.

## Artifacts

The task writes these files on the remote host:

```text
~/.dante/nemoclaw/agent-eval/
  metrics.json
  summary.json
  final-report.md
  scenarios/
    <scenario-name>/
      request.json
      response.json
      result.json
      final.md
```

`archive-nemoclaw-run` copies this directory into the run bundle under `agent-eval/` when the workflow has executed `agent-eval`.

## Examples

### Evaluate OpenClaw After Validation

```yaml
tasks:
  agent-eval:
    agent: "openclaw"
    model: "openclaw/default"
    stream: true
    fail_on_eval_failure: false
    scenarios:
      - name: "provider-agent-summary"
        prompt: "Return exactly five short lines: provider=ollama, agent=openclaw, model=openclaw/default, endpoint=http://127.0.0.1:18789/v1, purpose=DANTE agent efficacy evaluation."
        required_facts:
          - name: "provider"
            pattern: "provider=ollama"
          - name: "agent"
            pattern: "agent=openclaw"
          - name: "endpoint"
            pattern: "endpoint=http://127.0.0.1:18789/v1"
        forbidden_claims:
          - name: "unsupported_external_logs"
            pattern: "I checked external logs"

workflows:
  deploy-nemoclaw-with-ollama:
    - name: deploy-ollama
    - name: deploy-nemoclaw
    - name: validate-nemoclaw
    - name: agent-eval
    - name: aiperf
    - name: archive-nemoclaw-run
```

Run locally:

```bash
DANTE_GLOBAL_BLOCKONEXIT=never \
./src/dante/dante execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --workflow deploy-nemoclaw-with-ollama
```

### Evaluate Nemotron NIM Through OpenClaw

```yaml
tasks:
  agent-eval:
    agent: "openclaw"
    model: "openclaw/default"
    scenarios:
      - name: "nim-nemotron-content"
        prompt: "Reply exactly: NIM_OPENCLAW_OK"
        required_facts:
          - name: "expected_marker"
            pattern: "NIM_OPENCLAW_OK"
```

For Qwen NIM compatibility tests, use `request_body_overrides.chat_template_kwargs.enable_thinking: false` when the endpoint otherwise returns reasoning-only output without assistant `content`.

### Evaluate A Direct Provider Endpoint

```yaml
tasks:
  agent-eval:
    agent: "direct"
    base_url: "http://127.0.0.1:8000/v1"
    model: "nvidia/nvidia-nemotron-nano-9b-v2"
    headers: {}
    scenarios:
      - name: "direct-provider-smoke"
        prompt: "Reply exactly: DIRECT_OK"
        required_facts:
          - name: "direct_ok"
            pattern: "DIRECT_OK"
```
