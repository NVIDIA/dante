# NemoClaw AIPerf Performance Profiles

Use this reference when creating or updating `tasks.aiperf` in a NemoClaw workspace. Choose one profile explicitly and record the choice in the workspace `README.md` so later agents know whether the run was a smoke check or a benchmark.

Generated deploy workflows also include `agent-eval` before `aiperf`. Use `agent-eval` for deterministic task-efficacy checks such as required facts, hallucination flags, quality score, wall-clock time, and time-to-first-token. Use the AIPerf profile below for synthetic latency and throughput only.

For generated standard workspaces, apply the selected profile with:

```bash
python3 src/dante/tasks/nemoclaw/skills/exercise-nemoclaw-workflows/scripts/generate_workspace.py \
  --profile <spark1|spark2|csp> \
  --aiperf-profile <demo|smoke|spark-balanced|short-comparison|latency-shape|throughput-sweep|long-context-output|full-matrix> \
  --output <workspace> \
  --force
```

## Selection Rules

- Default generated standard workspaces to **Spark Balanced** so the built-in AIPerf step produces useful low-concurrency latency and throughput data for all-provider OpenClaw/Hermes comparisons without making every run a stress test.
- Generated provider-specific and `dante-demo-all-*` configs use **Demo** regardless of the standard workspace profile.
- Use **Smoke** only when the operator needs a quick wiring check.
- Use **Spark Balanced** for the normal Spark all-provider performance comparison run.
- Use **Short Comparison** when comparing spark1 vs spark2 or NIM vs vLLM/Ollama and the operator wants a faster iterative result.
- Use **Throughput Sweep** only when the operator explicitly wants deeper load-scaling data across higher concurrency levels.
- Use **Long Context / Long Output** only when input or output length behavior is the point of the run.
- Use **Full Matrix** only for publication-quality or overnight runs.
- Keep `request_count >= max(concurrency)`. If `concurrency` includes `50`, set `request_count` to at least `50`.
- Avoid `ignore_eos:true` for quick runs. It improves fixed-output comparability, but usually makes tests slower because the model keeps generating instead of stopping naturally.
- For Qwen NIM targets, set target-level `request_body_overrides.chat_template_kwargs.enable_thinking: false` on both the direct provider target and the OpenClaw/Hermes agent target. Qwen NIM rejects `reasoning_effort:none`, and if thinking stays enabled it can spend the full output budget on `reasoning_content` without returning assistant `content`, which makes OpenClaw emit `incomplete_result`.
- Generated direct Ollama targets set `--use-legacy-max-tokens` because Ollama consumes `max_tokens`, not `max_completion_tokens`. Spark's default Nemotron 3.5 Lightning 30B direct target also sets `request_body_overrides.reasoning_effort: "none"` so the proxy injects the literal string after AIPerf serializes the request. AIPerf 0.8 can coerce `none` to JSON null through `--extra-inputs`, even with the JSON-object form. This override is limited to that direct model target; agent targets and other models retain their existing settings.
- With the default Docker runner, put `NGC_API_KEY` or `NVIDIA_API_KEY` in `.env` before pulling the `nvcr.io` AIPerf image.
- Always set the AIPerf endpoint targets explicitly in `tasks.aiperf`. Generated workspaces must benchmark the selected direct provider endpoint and the active OpenClaw or Hermes agent API in the same task. Do not depend on `deploy-ollama`, `deploy-vllm`, or `deploy-nim` results to supply target URLs or models; task-level retry must remain self-contained.
- Standard generated non-demo profiles set `header_proxy_timeout_seconds: 300` for OpenClaw header-injection targets and pass `--no-server-metrics` because OpenClaw/Hermes endpoints do not provide AIPerf's optional server metrics API. Generated demo configs keep the same `300s` proxy timeout so slow agent initialization is not mistaken for broken wiring, keep both direct provider and agent targets, disable streaming, and avoid pulling the AIPerf image.

## Endpoint And Model Target

Every AIPerf profile is a matrix override layered on top of explicit endpoint
targets. For standard NemoClaw/Hermes workspaces, use one direct provider
target plus one active agent target:

```yaml
aiperf:
  skip_unreachable_targets: true
  header_proxy_timeout_seconds: 300
  targets:
    ollama-direct:
      group: "direct"
      provider: "ollama"
      base_url: "http://127.0.0.1:11434/v1"
      models:
        - "nemotron-3.5-lightning:30b"
      tokenizer: "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
      require_models_available: true
    openclaw-agent:
      group: "agent"
      provider: "ollama"
      agent: "openclaw"
      base_url: "http://127.0.0.1:18789/v1"
      models:
        - "openclaw/default"
      headers:
        Authorization: "Bearer ${OPENCLAW_GATEWAY_TOKEN}"
        x-openclaw-agent-id: "main"
    hermes-agent:
      group: "agent"
      provider: "ollama"
      agent: "hermes"
      base_url: "http://127.0.0.1:8642/v1"
      headers:
        Authorization: "Bearer ${HERMES_API_SERVER_KEY}"
      models:
        - "nemotron-3.5-lightning:30b"
  tokenizers:
    "nemotron-3.5-lightning:30b": "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
    "openclaw": "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
    "openclaw/default": "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
    "hermes": "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
  ui: "none"
  extra_args:
    - "--no-server-metrics"
```

For vLLM or NIM, replace `ollama-direct` with `vllm-direct` or `nim-direct`
at `http://127.0.0.1:8000/v1` and set the model/tokenizer to the selected
runtime model. For Qwen NIM, add this block to the direct and agent targets:

```yaml
request_body_overrides:
  chat_template_kwargs:
    enable_thinking: false
```

Use direct-only `runtime`, `openai_base_url`, and `models` only when the
operator explicitly asks to bypass OpenClaw/Hermes entirely.

The direct provider target is not a substitute for the agent target. It is a
diagnostic baseline for cases where Ollama, vLLM, or NIM is healthy but
OpenClaw/Hermes fails because of auth/header injection, gateway routing,
sandbox policy, model aliasing, streaming translation, response-shape
normalization, tool metadata handling, or agent timeout behavior.

## Smoke

One fast cell that proves the runtime, tokenizer, metrics export, and visualizer path are working. Keep this profile intentionally tiny on DGX Spark and CSP/EC2 workspaces because Ollama can fall back to CPU for some models, and a normal 200-token/128-token profile may take longer than the task timeout.

```yaml
aiperf:
  concurrency: [1]
  input_tokens: [20]
  output_tokens: [8]
  request_count: 1
  warmup_requests: 0
  timeout_seconds: 300
  endpoint_timeout_seconds: 300
  header_proxy_timeout_seconds: 300
  endpoint_type: "chat"
  streaming: true
  extra_args:
    - "--no-server-metrics"
  fail_on_benchmark_error: false
```

Expected behavior: one AIPerf Docker container after any optional warmup. Use this when the operator mostly needs a wiring check.

## Demo

The generated provider-specific `dante-demo-<provider>-<agent>.yaml` configs
use this profile for short demos. They run both the selected direct provider
target and the active OpenClaw or Hermes agent target, do not pull the AIPerf
image, and use non-streaming chat to keep the visual flow simple. The legacy
`dante-demo-nemoclaw.yaml` and `dante-demo-nemohermes.yaml` filenames remain
Ollama aliases.

DeepCode workflows in the provider-specific NemoClaw demo configs do not run
AIPerf. They use the same short demo config files, onboard
`langchain-deepagents-code`, run `validate-nemo-deep-code`, and archive the
result.

```yaml
aiperf:
  concurrency: [1]
  input_tokens: [32]
  output_tokens: [128]
  request_count: 1
  warmup_requests: 0
  timeout_seconds: 300
  endpoint_timeout_seconds: 300
  header_proxy_timeout_seconds: 300
  endpoint_type: "chat"
  streaming: false
  pull_container_image: false
  fail_on_benchmark_error: false
```

Expected behavior: one short direct-provider request and one agent-path request after deploy and validation. This is smoke validation, not a statistically useful performance comparison.

The 128-token completion allowance gives agent tool calls room to serialize.
A 16-token cap reproduced HTTP 500 errors from OpenClaw when the provider
returned incomplete tool-call arguments. This is a maximum, not a forced
output length; keep natural stopping enabled. Synthetic text can still trigger
tool searches, so an agent request can take longer than the direct request.
Inspect raw request errors even when the best-effort workflow finishes.

## Spark Balanced

The default generated profile for Spark-class systems. It keeps the useful
single-user and modest-concurrency signal while avoiding the high-concurrency
cells that make all-provider OpenClaw/Hermes runs take too long.

```yaml
aiperf:
  concurrency: [1, 2, 5]
  input_tokens: [200]
  output_tokens: [128]
  request_count: 20
  warmup_requests: 1
  timeout_seconds: 1800
  endpoint_timeout_seconds: 900
  header_proxy_timeout_seconds: 300
  endpoint_type: "chat"
  streaming: true
  extra_args:
    - "--no-server-metrics"
  fail_on_benchmark_error: false
```

Expected measured cells per runtime/model: `3`.

## Short Comparison

Small enough for iterative testing while still showing single-user and modest concurrent behavior.

```yaml
aiperf:
  concurrency: [1, 5, 10]
  input_tokens: [200]
  output_tokens: [128]
  request_count: 30
  warmup_requests: 2
  timeout_seconds: 1800
  endpoint_timeout_seconds: 900
  header_proxy_timeout_seconds: 300
  endpoint_type: "chat"
  streaming: true
  extra_args:
    - "--no-server-metrics"
  fail_on_benchmark_error: false
```

Expected measured cells per runtime/model: `3`.

## Latency Shape

Measures prompt-length sensitivity while keeping output short.

```yaml
aiperf:
  concurrency: [1]
  input_tokens: [200, 1000, 4000]
  output_tokens: [128]
  request_count: 10
  warmup_requests: 1
  timeout_seconds: 1200
  endpoint_timeout_seconds: 900
  header_proxy_timeout_seconds: 300
  endpoint_type: "chat"
  streaming: true
  extra_args:
    - "--no-server-metrics"
  fail_on_benchmark_error: false
```

Expected measured cells per runtime/model: `3`.

## Throughput Sweep

Measures scaling across concurrency without also multiplying input and output lengths.

```yaml
aiperf:
  concurrency: [1, 2, 5, 10, 25, 50]
  input_tokens: [200]
  output_tokens: [128]
  request_count: 50
  warmup_requests: 2
  timeout_seconds: 1800
  endpoint_timeout_seconds: 1200
  header_proxy_timeout_seconds: 300
  endpoint_type: "chat"
  streaming: true
  extra_args:
    - "--no-server-metrics"
  fail_on_benchmark_error: false
```

Expected measured cells per runtime/model: `6`.

## Long Context / Long Output

Use when the operator specifically wants longer prompts or longer generated responses. This can become slow on DGX Spark class systems.

```yaml
aiperf:
  concurrency: [1, 5]
  input_tokens: [1000, 4000]
  output_tokens: [128, 512]
  request_count: 10
  warmup_requests: 1
  timeout_seconds: 3600
  endpoint_timeout_seconds: 1800
  header_proxy_timeout_seconds: 300
  endpoint_type: "chat"
  streaming: true
  extra_args:
    - "--no-server-metrics"
  fail_on_benchmark_error: false
```

Expected measured cells per runtime/model: `8`.

## Full Matrix

Use only when the user explicitly accepts a long run. This is the historical broad sweep and can take hours.

```yaml
aiperf:
  concurrency: [1, 2, 5, 10, 25, 50]
  input_tokens: [200, 1000, 4000]
  output_tokens: [128, 512]
  request_count: 50
  warmup_requests: 2
  timeout_seconds: 3600
  endpoint_timeout_seconds: 1800
  header_proxy_timeout_seconds: 300
  endpoint_type: "chat"
  streaming: true
  extra_args:
    - "--no-server-metrics"
  fail_on_benchmark_error: false
```

Expected measured cells per runtime/model: `36`.

## Fixed Output Length

If the operator needs strict output-token comparability, add `ignore_eos:true`. This may reduce yellow AIPerf output-sequence-length warnings, but it usually increases runtime.

```yaml
aiperf:
  extra_args:
    - "--no-server-metrics"
    - "--extra-inputs"
    - "ignore_eos:true"
```

If the runtime supports minimum token controls and fixed 512-token completions are required, use:

```yaml
aiperf:
  extra_args:
    - "--no-server-metrics"
    - "--extra-inputs"
    - "ignore_eos:true"
    - "--extra-inputs"
    - "min_tokens:512"
```

Provider support differs. vLLM and NIM are more likely to honor these controls than Ollama. Always inspect the actual generated token counts in `profile_export_aiperf.json`.

## Cross-Runtime Comparison

Use this only when all runtime endpoints are already up and reachable from the target host.

AIPerf runs on the target host over SSH. With the default Docker runner, Dante uses host networking for the AIPerf container so endpoint URLs such as `http://127.0.0.1:8000/v1` resolve to the target host. SSH forwards configured by `connect-nemoclaw-vm` are for operator and visualizer access; do not point AIPerf at those forwarded local ports unless the benchmark is intentionally running from the operator machine.

```yaml
aiperf:
  runtime_endpoints:
    ollama: "http://127.0.0.1:11434/v1"
    vllm: "http://127.0.0.1:8000/v1"
    nim: "http://127.0.0.1:8000/v1"
  runtimes:
    - "ollama"
    - "vllm"
    - "nim"
  models:
    - "<served-model-id>"
```

Use the same model family, tokenizer mapping, prompt lengths, output lengths, and request counts across runtimes. If runtime endpoints serve different model IDs, set `models` and `tokenizers` explicitly.

## Runtime Estimate

AIPerf runs one measured Docker container per matrix cell:

```text
runtime_count * model_count * concurrency_count * input_token_count * output_token_count
```

Add one more container per runtime/model if `warmup_requests > 0`. The task currently runs cells sequentially, so reducing matrix dimensions is the main way to shorten the run.

## Interpreting Results

Read the normalized NemoClaw metrics from `engine/stats.json` first. Then inspect raw AIPerf artifacts under the path reported by `nemoclaw_aiperf_artifact_dir` or the `artifact_dir` field in `~/.dante/nemoclaw/aiperf/metrics.json`.

Use these fields for the operator summary:

- `status`, `run_count`, `successful_runs`, `failed_runs`, and `errors`: say whether the run completed, partially completed, or only produced failure diagnostics.
- `runtime`, `model`, `concurrency`, `input_tokens_mean`, and `output_tokens_mean`: identify the exact test cell before comparing numbers.
- `ttft_p50/p90/p99`: time to first token. Use this for perceived responsiveness.
- `itl_p50/p90/p99`: inter-token latency. Use this for streaming smoothness.
- `request_latency_p50/p90/p99`: end-to-end request latency. Use this for full response wait time.
- `output_tokens_per_second`: aggregate generation throughput for the measured run.
- `requests_per_second`: completed request throughput.
- `tokens_per_second_per_user`: approximate per-user streaming/generation rate at that concurrency.
- `errors`: failed or invalid AIPerf requests inside a run. Nonzero values make the throughput result suspect.

When explaining a smoke profile, avoid overclaiming. A single `concurrency: [1]`, `request_count: 1` run proves wiring and gives a rough latency sample; it is not enough for capacity planning.

When explaining comparison profiles:

- Compare only rows with the same model family, tokenizer, input tokens, output tokens, request count, streaming mode, and fixed-output settings.
- Prefer p50 for typical behavior and p90/p99 for tail behavior. If p99 is much higher than p50, call out instability or queueing.
- Throughput should generally increase with concurrency until saturation. If throughput drops or errors rise as concurrency increases, identify that as the practical limit for that host/runtime/model.
- If `output_tokens_per_second` improves but `request_latency_p90/p99` worsens sharply, describe it as higher aggregate throughput with worse user latency.
- If the yellow output-sequence-length warnings appeared, note that natural EOS made generated output shorter than requested. That can make latency look better than a strict fixed-output run.
- If `ignore_eos:true` or `min_tokens` was used, note that results are better for fixed-output comparability but can be slower than natural-answer latency.

## Expected-Range Perf Reports

When the operator asks for a performance summary, produce observed-versus-expected tables instead of only raw metrics. Expected ranges are health bands for triage, not hard SLAs. Build them in this order:

1. Prefer a prior successful run on the same workspace, host, GPU, profile, model, target, streaming mode, and fixed-output setting.
2. If no exact prior run exists, use the latest same-host same-runtime run with the same model family and profile, and call the range heuristic.
3. If no local baseline exists, use the Spark GB10 bands below and label them heuristic. For the new Nemotron NIM and Ollama defaults, report `baseline needed` until at least one successful local run exists.
4. If output sequence length, model family, tokenizer, request count, streaming mode, or fixed-output controls differ, mark the row `not comparable`.

Use this report shape:

```markdown
Latest usable perf run is `<run-id>` (`<workflow>`). The adjacent `<run-id>` run is destroy-only, so it is excluded.

| Target | Model | Observed C10 output tok/s | Expected range | Output length behavior | Expected range | Finding |
| --- | --- | ---: | ---: | --- | --- | --- |
| `vllm-direct` | `<model>` | `<value>` | `<range>` | avg `<tokens>` | `<range>` | Healthy. |

| Target | Observed C10 p50 latency | Expected range | Observed C10 p50 TTFT | Expected range | Finding |
| --- | ---: | ---: | ---: | ---: | --- |
| `vllm-direct` | `<value>` | `<range>` | `<value>` | `<range>` | Healthy. |
```

Always include:

- A one-sentence run context with workspace, run id, workflow, provider set, GPU, profile, matrix, and whether any newer destroy-only run was skipped.
- A compact primary-cell AIPerf table first, especially in visualizer HTML, with columns `Run`, `Target`, `Conc.`, `Status`, `Failed req.`, `Req/s`, `Out tok/s`, `Tok/s/user`, `p50 latency`, `p90 latency`, `p50 TTFT`, and `p90 TTFT`. Use `Spark1` and `Spark2` in the `Run` column for Spark comparison pages; keep the same column for single-workspace pages. Include only targets configured in the archived workflow's AIPerf summary or task config; do not add direct-provider, OpenClaw, or Hermes rows solely because they are useful comparison targets. When a configured primary target is absent from the archived result rows, render that configured target as `not run` with `n/a` metrics. Start the visualizer iframe body with this table in a white card, without a duplicate title above it, and use the visualizer table treatment: muted gray header band, thin row separators, dense padding, bold row text, and rounded status pills. Put complete normalized AIPerf fields in a later minutiae table, not before this compact table.
- A throughput table with observed output tokens/sec, expected range, output length behavior, expected output length range, and a clear finding.
- A latency table with p50 request latency and p50 TTFT versus expected ranges.
- Validity notes for missing artifacts, null metrics, raw `error_summary`, `Unsupported OpenAI object type: None`, profile timeouts, output-sequence-length mismatch, and any target that is skipped because `/models` is unreachable.
- A bottom-line conclusion that separates direct-provider health from OpenClaw/Hermes agent-layer health.

For `short-comparison` with `output_tokens: [128]`, an output length average of about `126-130` tokens is healthy for fixed-output comparison. If a model produces far less or far more, mark throughput and latency as not comparable to true 128-token rows unless the operator explicitly asked to measure natural-EOS behavior.

Use these Spark GB10 heuristic bands when no better local baseline exists:

| Target class | Model/runtime example | C10 output tok/s | C10 p50 latency | C10 p50 TTFT | Output length expectation |
| --- | --- | ---: | ---: | ---: | --- |
| `vllm-direct` | `nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4` on `vllm/vllm-openai:v0.27.1` | `baseline needed` | `baseline needed` | `baseline needed` | `126-130` when fixed-output controls are active |
| `nim-direct` | `nvidia/nemotron-3.5-lightning-30b-a3b` NIM 2.0.13 | `baseline needed` | `baseline needed` | `baseline needed` | `126-130` when fixed-output controls are active |
| `ollama-direct` | `nemotron-3.5-lightning:30b` | `baseline needed; natural EOS or hidden reasoning can make this not comparable unless OSL is controlled` | `baseline needed` | `baseline needed` | `126-130` when fixed-output controls are active |
| OpenClaw/Hermes agent over vLLM | same served model as direct vLLM | should complete all C1/C5/C10 cells | direct vLLM plus modest overhead | `<2s` | `126-130` |
| OpenClaw/Hermes agent over NIM | same served model as direct NIM | should complete all C1/C5/C10 cells | direct NIM plus modest overhead | `<2s` | `126-130` |

If the direct provider is healthy but the agent-layer target is slow, has null metrics, parser errors, or AIPerf timeouts, report it as an agent/API compatibility or gateway behavior issue. Do not average agent failures into direct-provider performance.

Useful report commands:

```bash
latest="$(find "$WORKSPACE/reports" -mindepth 1 -maxdepth 1 -type d | sort | tail -n1)"
jq -r '.[] | select(.name|startswith("nemoclaw_aiperf")) | [.attributes.path, (.attributes.value // .value // .sum // .avg // "")] | @tsv' "$latest/engine/stats.json"
```

If the normalized stats are sparse, inspect the remote metrics artifact directly:

```bash
ssh <ssh-user>@<target-host> 'jq "." ~/.dante/nemoclaw/aiperf/metrics.json'
```

For raw per-cell details:

```bash
ssh <ssh-user>@<target-host> 'find ~/.dante/nemoclaw/aiperf/artifacts -name profile_export_aiperf.json | sort'
```

Final benchmark summaries should include:

- Profile used: smoke, short comparison, latency shape, throughput sweep, long context/output, or full matrix.
- Matrix size and elapsed time.
- Best and worst cells by p50 latency, p90/p99 latency, output tokens/sec, and requests/sec.
- Any failed cells, nonzero error counts, missing profile exports, tokenizer warnings, OSL mismatch warnings, or timeout events.
- Clear next step: keep smoke profile, run short comparison, run throughput sweep, reduce matrix, or rerun with fixed-output controls.
