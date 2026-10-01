# AIPerf

The workspace generator defaults to AIPerf **0.13.0**. Before generating a new
benchmark workspace, check the [latest stable NGC release](https://catalog.ngc.nvidia.com/orgs/nvidia/ai-dynamo/containers/aiperf)
and ask whether to use it if the operator has not specified a version. An explicit
version or request for the latest release already selects it. Pin the selected
version, record it in the workspace README, and use it for every provider pass.
Existing workspaces retain their configured image until explicitly updated.

## Overview

The `aiperf` task connects to a NemoClaw host over SSH, runs AIPerf against one or more OpenAI-compatible inference endpoints, keeps every raw `profile_export_aiperf.json` artifact, normalizes the benchmark output into a compact summary, and publishes that summary into Dante's report `stats.json` for the visualizer.

Use `agent-eval` when the question is whether an OpenClaw, Hermes, or direct provider endpoint completed a real task correctly. Use `aiperf` when the question is latency, throughput, concurrency, token-shape behavior, or direct-provider versus agent-layer performance.

Use this task after `deploy-ollama`, `deploy-vllm`, `deploy-nim`, `deploy-nemoclaw`, or `deploy-nemohermes` has started an OpenAI-compatible endpoint. Standard generated NemoClaw workspaces use `targets` to benchmark the selected direct provider endpoint and the active OpenClaw or Hermes agent API in the same run. For direct-only provider benchmarking, configure `runtime`, `openai_base_url`, and `models` instead.

The normalized summary includes runtime, model, GPU type/count, concurrency, synthetic input/output token sizes, TTFT percentiles, inter-token latency percentiles, request latency percentiles, throughput, per-user tokens per second, and error counts. The raw AIPerf export remains the canonical source for detailed analysis.

For fair cross-runtime comparison, use the same tokenizer and prompt/output settings across Ollama, vLLM, and NIM. vLLM and NIM often expose controls such as `ignore_eos` or `min_tokens`; Ollama may not behave identically, so compare raw latency and normalized token throughput. Generated direct Ollama targets use `--use-legacy-max-tokens` to enforce the output limit. For the default Nemotron 3 Nano 30B model, target-level `request_body_overrides.reasoning_effort: "none"` disables hidden reasoning. The proxy injects this literal string after AIPerf serializes the request; AIPerf 0.8 can coerce `none` to JSON null through `--extra-inputs`, including its JSON-object form. For Qwen NIM, use target-level `request_body_overrides` with `chat_template_kwargs.enable_thinking: false`; `reasoning_effort:none` is not a valid NIM value for that model.

## Configuration

The `aiperf` task configuration is defined under the `tasks.aiperf` section of your provider YAML file.

When `ssh.ip_address` is set at the top level and the SSH user is set by either `ssh.user` or `SSH_USER`, you do not need to set `tasks.aiperf.hostname` or `tasks.aiperf.user`.

The remote host must have `python3`, Docker, and NVIDIA Container Toolkit available. By default, Dante runs AIPerf through the NVIDIA NGC AIPerf container and mounts the raw artifact directory into the container. Set `runner: local` only when the host should use a preinstalled AIPerf binary or a Dante-managed Python virtual environment.

For `nvcr.io` AIPerf images, Dante logs in to NGC before pulling when `NGC_API_KEY` or `NVIDIA_API_KEY` is present in the workflow environment. The login uses Docker `--password-stdin` so the API key is not written into the task report or process arguments.

When `runner: docker` is used, Dante runs the AIPerf container with host networking. Runtime deploy tasks publish host-local OpenAI-compatible URLs such as `http://127.0.0.1:8000/v1`; host networking makes that loopback address resolve to the remote target host instead of the transient AIPerf container. The `connect-nemoclaw-vm` SSH forwards are for operator and visualizer access from the Dante side, while AIPerf itself benchmarks from the target host.

When a target defines `headers` or `request_body_overrides`, Dante starts a loopback proxy on the remote host before forwarding to the configured `base_url`. Header injection is intended for agent paths such as OpenClaw that need `Authorization` and `x-openclaw-agent-id` headers. Request body overrides deep-merge configured JSON fields into `/chat/completions` payloads before they reach the upstream endpoint. The proxy forwards available streaming response bytes immediately, so first-token timing does not wait for the upstream response to finish. Header values may reference remote state or environment variables as `${NAME}`; for OpenClaw, Dante derives `${OPENCLAW_GATEWAY_TOKEN}` from `OPENCLAW_DASHBOARD_URL` in `validate.env`, and generated Hermes targets use `${HERMES_API_FORWARD_PORT}` from the same file. The proxy writes sanitized upstream request diagnostics to `~/.dante/nemoclaw/aiperf/artifacts/diagnostics/<target>/header-proxy.jsonl`, including method, path, upstream URL, sanitized request and response headers, injected header names, request-body override keys, upstream status, content type, byte counts, bounded request/response body previews, and the configured `header_proxy_timeout_seconds`.

The direct provider endpoint can pass while the OpenClaw or Hermes endpoint fails. In that case, the runtime is usually healthy and the failure is in the agent/gateway path: auth or header injection, sandbox egress policy, gateway routing, model aliasing, streaming translation, OpenAI response-shape normalization, tool metadata handling, or agent timeout behavior. Keep the direct and agent targets side by side when diagnosing these failures.

For failed or suspicious HTTP calls, Dante also prints bounded `AIPerf HTTP diagnostic ...` JSON lines into the task logs. Diagnostics redact sensitive header values and token-like URL query values by default in both task logs and JSONL artifacts. Set `AIPERF_UNREDACTED=true` only for short-lived local debugging when raw OpenClaw, Hermes, or provider API compatibility details are required; do not enable unredacted output in CI or shared run bundles. The log output is intentionally capped to avoid flooding the visualizer; the JSONL artifact is the complete per-request diagnostic record.

Each run writes `~/.dante/nemoclaw/aiperf/metrics.json` and `~/.dante/nemoclaw/aiperf/summary.json` on the remote host, stores raw profile artifacts under `~/.dante/nemoclaw/aiperf/artifacts`, and publishes the metrics JSON into Dante's report `stats.json`.

Before each target/model benchmark, Dante sends one small `/chat/completions` probe and stores the sanitized request/response at `~/.dante/nemoclaw/aiperf/artifacts/diagnostics/<target>/<model>/chat-completion-probe.json`. For agent targets, Dante also probes the inferred direct backend endpoint when `deploy.env` or provider state exposes one, then records compact `direct_backend_probes` in the summary. Use these artifacts to diagnose OpenAI compatibility issues such as missing `object` fields in streaming chunks or non-streaming responses and to determine whether the direct provider works while the agent gateway rewrites the response. Dante also treats an AIPerf profile export with no successful requests and only request errors as a failed matrix entry, even when the AIPerf process exits with code `0`.

By default, agent targets also get two isolation benchmark targets: a direct-backend streaming benchmark against the inferred provider endpoint, and a non-streaming benchmark through the same agent endpoint. Generated workspaces still include an explicit direct provider target because it has the stable, provider-specific target name and model. When an agent target for `ollama`, `vllm`, or `nim` is configured without a matching explicit direct target, AIPerf records a benchmark-contract warning in the summary. AIPerf benchmark failures are best-effort unless `fail_on_benchmark_error: true` is set: Dante records `benchmark_status: warning`, prints visible `WARNING:` lines, keeps all failure details in the metrics and run bundle, and exits successfully so the workflow can continue to the next provider. If the primary streaming agent benchmark fails but at least one isolation benchmark succeeds, the warning also identifies that the failure was isolated to the agent path.

While the benchmark is running, Dante streams the foreground AIPerf process stdout/stderr into the visualizer Logs tab in near real time. The same output is also retained in each matrix entry's `aiperf.log` artifact.

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, the task is skipped |
| `hostname` | string | `""` | No | Optional task-level override for the NemoClaw host. If omitted, the task falls back to `ssh.ip_address` or a preceding `provision-nemoclaw-vm` result |
| `user` | string | `""` | No | Optional task-level override for the SSH username. If omitted, the task falls back to `ssh.user` |
| `sudo_password` | string | `""` | No | Optional sudo password override kept for consistency with other NemoClaw host tasks |
| `state_dir` | string | `"~/.dante/nemoclaw"` | No | Remote directory used to store normalized AIPerf metrics |
| `artifact_dir` | string | `"~/.dante/nemoclaw/aiperf/artifacts"` | No | Remote directory used to store raw AIPerf profile artifacts |
| `runner` | string | `"docker"` | No | AIPerf execution mode. Use `docker` for the NGC AIPerf container or `local` for a host binary |
| `container_image` | string | `"nvcr.io/nvidia/ai-dynamo/aiperf:0.13.0"` | No | AIPerf container image used when `runner` is `docker` |
| `pull_container_image` | boolean | `true` | No | Pull the AIPerf container image before running benchmarks |
| `container_use_gpus` | boolean | `true` | No | Pass `--gpus all` to the AIPerf container so GPU telemetry can be collected when available |
| `container_args` | list | `[]` | No | Additional raw `docker run` arguments inserted before the AIPerf container image |
| `aiperf_binary` | string | `"aiperf"` | No | AIPerf executable name or absolute path on the remote host when `runner` is `local` |
| `install_if_missing` | boolean | `false` | No | When `runner` is `local`, install AIPerf into a Dante-managed Python virtual environment when `aiperf_binary` is not found |
| `aiperf_package` | string | `"aiperf"` | No | Python package spec installed when `runner` is `local` and `install_if_missing` is true, for example `aiperf` or `aiperf==0.13.0` |
| `aiperf_venv` | string | `"~/.dante/nemoclaw/aiperf/venv"` | No | Remote Python virtual environment path used for Dante-managed local AIPerf installs |
| `runtime` | string | `""` | No | Runtime label for a single endpoint, for example `ollama`, `vllm`, or `nim` |
| `runtime_endpoints` | map | `{}` | No | Map of runtime name to OpenAI-compatible base URL, used to benchmark multiple active runtimes in one matrix |
| `openai_base_url` | string | `""` | No | OpenAI-compatible base URL for a single runtime endpoint |
| `targets` | map | `{}` | No | Named endpoint targets. Use this for direct provider plus OpenClaw/Hermes agent benchmark matrices |
| `skip_unreachable_targets` | boolean | `false` | No | Skip unreachable or model-mismatched targets as long as at least one target benchmarks successfully |
| `models` | list | `[]` | No | Model identifiers to benchmark. Set explicitly for retryable workflows. If empty, the task discovers `data[0].id` from `/models` for each endpoint |
| `runtimes` | list | `[]` | No | Runtime labels to benchmark. If empty, the task uses `runtime` or `runtime_endpoints` keys |
| `concurrency` | list | `[1]` | No | Concurrent request counts to benchmark |
| `input_tokens` | list | `[200]` | No | Synthetic input token means passed to AIPerf |
| `output_tokens` | list | `[128]` | No | Synthetic output token means passed to AIPerf |
| `request_count` | integer | `20` | No | Number of requests AIPerf sends for each matrix entry. Dante raises this to `max(concurrency)` when needed because AIPerf rejects lower values |
| `warmup_requests` | integer | `0` | No | Number of requests for the initial AIPerf warmup profile. Use `0` to skip warmup for short smoke runs |
| `timeout_seconds` | integer | `3600` | No | Per-profile AIPerf command timeout in seconds |
| `endpoint_timeout_seconds` | integer | `300` | No | Seconds to wait for each OpenAI-compatible `/models` endpoint |
| `header_proxy_timeout_seconds` | integer | `300` | No | Per-request timeout in seconds for Dante's request proxy used by targets with `headers` or `request_body_overrides` |
| `endpoint_type` | string | `"chat"` | No | AIPerf endpoint type, normally `chat` |
| `tokenizer` | string | `""` | No | Tokenizer identifier passed to every AIPerf run. If empty, the task uses `tokenizers`, known NemoClaw model defaults, then the model name |
| `tokenizers` | map | `{}` | No | Optional per-model or per-runtime tokenizer map. Keys may be model ids, runtime names, or runtime/model pairs |
| `ui` | string | `"none"` | No | AIPerf UI mode. Use `none` for unattended Dante runs |
| `extra_args` | list | `[]` | No | Additional raw arguments appended to each `aiperf profile` command |
| `streaming` | boolean | `true` | No | If `true`, pass `--streaming` to AIPerf |
| `fail_on_benchmark_error` | boolean | `false` | No | If `true`, fail the task when any matrix entry fails. When `false`, benchmark failures are best-effort: individual failures are recorded as warnings and the workflow continues even if no benchmark succeeds |
| `run_isolation_benchmarks` | boolean | `true` | No | Automatically add direct-backend and non-streaming comparison benchmarks for agent targets such as OpenClaw and Hermes when the backend endpoint can be inferred from NemoClaw state |
| `warn_only_agent_failures_with_isolation` | boolean | `true` | No | Treat failed primary agent benchmarks as warning-only when at least one isolation benchmark succeeds, allowing the workflow to continue while keeping the warning in metrics and artifacts |

### Target Parameters

Each `targets.<name>` entry supports these fields.

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | Skip this target |
| `group` | string | `""` | No | Reporting group such as `direct` or `agent` |
| `provider` | string | `""` | No | Direct provider label such as `ollama`, `vllm`, or `nim` |
| `agent` | string | `""` | No | Agent label such as `openclaw` or `hermes` |
| `base_url` | string | `""` | Yes | OpenAI-compatible base URL for this target |
| `models` | list | `[]` | No | Models for this target. If empty, Dante discovers `data[0].id` from this target's `/models` response |
| `require_models_available` | boolean | `false` | No | Skip or fail the target when configured models are not advertised by `/models` |
| `endpoint_type` | string | parent `endpoint_type` | No | Per-target AIPerf endpoint type override |
| `tokenizer` | string | parent `tokenizer` | No | Per-target tokenizer override |
| `tokenizers` | map | `{}` | No | Per-target tokenizer map layered over `tasks.aiperf.tokenizers` |
| `headers` | map | `{}` | No | Headers Dante injects through a loopback proxy before AIPerf calls this target |
| `request_body_overrides` | map | `{}` | No | JSON object fields Dante deep-merges into `/chat/completions` request bodies through the loopback proxy |
| `extra_args` | list | `[]` | No | Additional AIPerf CLI args for this target only |
| `streaming` | boolean | parent `streaming` | No | Per-target streaming override |

## Results

| Result | Type | Description |
|--------|------|-------------|
| `hostname` | string | Hostname or IP used for SSH |
| `user` | string | SSH user used for the benchmark |
| `state_dir` | string | Remote state directory |
| `artifact_dir` | string | Remote raw artifact directory |
| `runtime` | string | Primary runtime label |
| `openai_base_url` | string | Configured single endpoint URL |
| `model_count` | integer | Number of explicitly configured models |
| `run_count` | integer | Number of benchmark matrix entries attempted |
| `successful_runs` | integer | Number of matrix entries with a normalized profile export |
| `failed_runs` | integer | Number of matrix entries that failed |
| `metrics` | string | Remote path to the visualizer metrics JSON artifact |
| `summary` | string | Remote path to the normalized summary JSON artifact |
| `profile_artifact` | string | Remote directory containing raw AIPerf artifacts |

The remote metrics and summary JSON files also include `benchmark_status`, `hard_failure`, `best_effort_benchmark_failure`, `warnings`, primary/isolation run counters, `chat_probes`, and `direct_backend_probes`. The AIPerf visualizer details show warning-only primary agent failures separately from hard task failures.

## Examples

### Benchmark Ollama nemotron-3-nano:30b

```yaml
tasks:
  deploy-ollama:
    preload_models:
      - "nemotron-3-nano:30b"
    listen_host: "0.0.0.0"
    port: 11434

  aiperf:
    runner: "docker"
    container_image: "nvcr.io/nvidia/ai-dynamo/aiperf:0.13.0"
    pull_container_image: true
    container_use_gpus: true
    runtime: "ollama"
    openai_base_url: "http://127.0.0.1:11434/v1"
    models:
      - "nemotron-3-nano:30b"
    concurrency: [1]
    input_tokens: [20]
    output_tokens: [8]
    request_count: 1
    warmup_requests: 0
    timeout_seconds: 300
    header_proxy_timeout_seconds: 300
    tokenizers:
      "nemotron-3-nano:30b": "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B-NVFP4"

workflows:
  benchmark-aiperf-with-ollama:
    - name: deploy-ollama
    - name: aiperf
```

Run locally:

```bash
./src/dante/dante execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --workflow benchmark-aiperf-with-ollama
```

### Benchmark a Preceding NIM Deploy

```yaml
tasks:
  deploy-nim:
    image: "nvcr.io/nim/nvidia/nvidia-nemotron-nano-9b-v2-dgx-spark:1.0.0-variant"
    model_name: "nvidia/nvidia-nemotron-nano-9b-v2"
    nim_served_model_name: "nvidia/nvidia-nemotron-nano-9b-v2"
    listen_host: "0.0.0.0"
    port: 8000

  aiperf:
    runner: "docker"
    container_image: "nvcr.io/nvidia/ai-dynamo/aiperf:0.13.0"
    pull_container_image: true
    container_use_gpus: true
    runtime: "nim"
    openai_base_url: "http://127.0.0.1:8000/v1"
    models:
      - "nvidia/nvidia-nemotron-nano-9b-v2"
    concurrency: [1, 2, 5, 10, 25, 50]
    input_tokens: [200, 1000, 4000]
    output_tokens: [128, 512]
    request_count: 50
    tokenizer: ""
    tokenizers:
      "nvidia/nvidia-nemotron-nano-9b-v2": "nvidia/NVIDIA-Nemotron-Nano-9B-v2"
    streaming: true
    fail_on_benchmark_error: false

workflows:
  benchmark-aiperf-with-nim:
    - name: deploy-nim
    - name: aiperf
```

Run locally:

```bash
./src/dante/dante execute --workspace "$HOME/nemoclaw_workspace" --config dante-nim-nemoclaw.yaml --workflow benchmark-aiperf-with-nim
```

### Benchmark Direct And Agent Paths

Generated workspaces include one direct provider target plus one active agent target for the selected runtime. The expanded pattern below lets one AIPerf task benchmark Ollama, vLLM, NIM, OpenClaw, or Hermes endpoints in the same run when multiple runtimes are already up. Inactive direct targets are skipped when their model is not advertised by `/models`; inactive agent targets are skipped when their endpoint is not reachable.

```yaml
tasks:
  aiperf:
    runner: "docker"
    skip_unreachable_targets: true
    targets:
      ollama-direct:
        group: "direct"
        provider: "ollama"
        base_url: "http://127.0.0.1:11434/v1"
        models: ["nemotron-3-nano:30b"]
        require_models_available: true
      vllm-direct:
        group: "direct"
        provider: "vllm"
        base_url: "http://127.0.0.1:8000/v1"
        models: ["nvidia/NVIDIA-Nemotron-Nano-9B-v2"]
        require_models_available: true
      nim-direct:
        group: "direct"
        provider: "nim"
        base_url: "http://127.0.0.1:8001/v1"
        models: ["nvidia/nvidia-nemotron-nano-9b-v2"]
        require_models_available: true
      openclaw-agent:
        group: "agent"
        agent: "openclaw"
        base_url: "http://127.0.0.1:18789/v1"
        models: ["openclaw/default"]
        headers:
          Authorization: "Bearer ${OPENCLAW_GATEWAY_TOKEN}"
          x-openclaw-agent-id: "main"
      hermes-agent:
        group: "agent"
        agent: "hermes"
        base_url: "http://127.0.0.1:${HERMES_API_FORWARD_PORT}/v1"
        models: ["nemotron-3-nano:30b"]
    concurrency: [1]
    input_tokens: [20]
    output_tokens: [8]
    header_proxy_timeout_seconds: 300
    extra_args:
      - "--no-server-metrics"
    request_count: 1
```

### Compare Already-Running Runtimes

```yaml
tasks:
  aiperf:
    runtime_endpoints:
      ollama: "http://127.0.0.1:11434/v1"
      vllm: "http://127.0.0.1:8000/v1"
      nim: "http://127.0.0.1:8001/v1"
    runtimes:
      - "ollama"
      - "vllm"
      - "nim"
    models:
      - "llama3.1:8b"
      - "qwen2.5-coder:7b"
    concurrency: [1, 2, 5, 10, 25, 50]
    input_tokens: [200, 1000, 4000]
    output_tokens: [128, 512]
    request_count: 50
    tokenizer: ""
    tokenizers:
      "llama3.1:8b": "meta-llama/Llama-3.1-8B-Instruct"
      "qwen2.5-coder:7b": "Qwen/Qwen2.5-Coder-7B-Instruct"

workflows:
  benchmark-aiperf:
    - name: aiperf
```

## Related Tasks

- `deploy-ollama` - Runs Ollama as a local inference provider
- `deploy-vllm` - Runs vLLM as an OpenAI-compatible local inference provider
- `deploy-nim` - Runs NVIDIA NIM as an OpenAI-compatible local inference provider
- `deploy-nemoclaw` - Installs NemoClaw and wires OpenClaw to the selected runtime
- `deploy-nemohermes` - Installs NemoHermes and wires Hermes to the selected runtime
- `validate-nemoclaw` - Runs Dante post-install NemoClaw validation
