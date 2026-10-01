# Archive NemoClaw Run

## Overview

The `archive-nemoclaw-run` task creates a local, machine-readable evidence bundle for a NemoClaw backend run. It also generates a deterministic analysis report from the collected evidence without an AI agent or network service.

The task writes manifest, timeline, log, metric, host snapshot, runtime, validation, agent-eval, nemo-deep-code, benchmark, telemetry, and cleanup artifacts into one report folder. It also validates that the bundle is structurally complete, JSON artifacts are parseable, and secret-looking values were redacted. It publishes measured outcomes and rule-based validity findings; it does not guess root causes or declare performance winners.

For each provider pass, the manifest uses the collected successful agent-deployment metrics to resolve the actual provider and model before generating analysis. Missing or failed deployment evidence does not turn workspace defaults into runtime facts. Resumed workflows that reuse an existing Ollama, vLLM, or NIM container recover its name from the selected provider's task state, so its inspect output and enabled Docker logs are captured even without a runtime deployment result. Raw deployment metrics remain unchanged.

Run this task after `validate-nemoclaw`, `agent-eval`, `validate-nemo-deep-code`, and `aiperf` so the bundle can include deployment results, validation metrics, task-efficacy metrics, Deep Code CLI artifacts, and raw AIPerf artifacts. If the workflow also destroys runtime resources while preserving the VM, run `archive-nemoclaw-run` after the destroy task to capture cleanup state.

By default, the bundle is written to the active report run directory:

```text
reports/<run-id>/
  manifest.json
  timeline.json
  bundle-check.json
  analysis/
    perf-summary.html
    perf-summary.json
    manifest.json
    passes/<snapshot-id>.json
  environment/
  deploy/
  validation/
  agent-eval/
  nemo-deep-code/
  benchmark/
  telemetry/
  destroy/
  logs/
  runtime/
  failure/
```

Dante writes the final engine report files after all tasks finish, so the sibling `engine/` directory still contains the final `report.json`, `log.json`, and `stats.json`.

## Manifest Contract

`manifest.json` records immutable run metadata for later analysis:

| Field | Description |
|-------|-------------|
| `workflow_name` | Active Dante workflow |
| `backend` | Selected provider from successfully collected deployment metrics; falls back to runtime results when unavailable. An explicit archive label overrides this display value |
| `agent` | Agent label, such as `openclaw` or `nemohermes` |
| `model` | Model from successfully collected deployment metrics, then an unambiguous runtime result, unless explicitly configured. Workspace agent defaults are not evidence of the current pass |
| `inference_provenance` | Actual provider, model, successful deployment status, and relative source artifact when available; retained even with explicit display labels |
| `started_at` / `ended_at` | Best-effort workflow time range derived from Dante lifecycle metrics |
| `dante.version` / `dante.git_commit_sha` | Dante build/version and VCS metadata when embedded by the Go build or supplied through environment variables |
| `cloud_instance` | Provider, instance ID, region, availability zone, instance type, and host/IP metadata when available |
| `image_artifacts` | Runtime image tags and resolved pull digests published by deploy tasks |
| `agent_eval_result` | Scenario count, pass/fail count, quality score, wall-clock time, and paths to task-efficacy artifacts when `agent-eval` ran |
| `nemo_deep_code_result` | Prompt count, pass/fail count, wall-clock time, and paths to Deep Code CLI artifacts when `validate-nemo-deep-code` ran |
| `benchmark_profile` | Configured benchmark profile label |
| `vm_reuse` | VM reuse identifier, instance ID, preserved VM flag, destroyed runtime components, and preserved cache/volume state |

`timeline.json` records lifecycle events from Dante task lifecycle metrics when available. For completed tasks it emits `started` and terminal events with `duration_ms`, `attempt`, and `occurrence`; older or incomplete runs fall back to configured/completed/running placeholders.

`bundle-check.json` records archive completeness without making performance judgments. It checks required files and directories, parses JSON artifacts, and reports post-redaction secret-shape findings without echoing secret values.

## Automatic Analysis

Every archive task generates `analysis/perf-summary.html`, the matching structured
`perf-summary.json`, and a Visualizer `manifest.json`. This is enabled by default
in existing and newly generated workspaces; no extra task, flag, model, or agent
is required. For example, a generated `dante-demo-all-nemoclaw.yaml` workflow
publishes the report at each existing `archive-nemoclaw-run` step.

The report contains compact AIPerf tables, task outcomes and durations, agent
scenario scores and missing facts, recorded errors, model/image provenance,
container state, archive checks, and cleanup already observed at archive time.
Agent quality comes from the configured required-fact/forbidden-claim rubric.
It is not an unrestricted assessment of answer quality.

Each archive snapshot retains its own raw AIPerf exports, matrix, agent results,
and provenance under `analysis/passes/`. Later provider passes cannot overwrite
those measurements. Retries with a different archive timestamp remain separate;
rerendering the same manifest and evidence replaces the same snapshot and is
byte-identical. Snapshots from a different run ID are excluded. Timestamps come
from the archived manifest, not the renderer's clock.

The analyzer supports legacy AIPerf configuration exports and the 0.13
`models.items` / `phases` layout. Each archive refresh recomputes derived findings
from retained raw exports, so parser fixes also apply to earlier passes without
changing measurements. Multiple profiling phases are treated as ambiguous.

| Finding | Deterministic rule |
| --- | --- |
| `valid` | Explicit successful process status/exit code, matching raw model/concurrency, required numeric metrics and supported units, no recorded request errors, and no limitations below |
| `invalid` | Failed or unknown process outcome, missing/unreadable raw JSON export, missing metrics or units, wrong model/concurrency, cancellation, request errors, or fewer successful requests than requested |
| `limited` | Archive check did not pass, fewer than 10 successful samples, missing error summary or streaming timing, unknown streaming mode, or output/token-usage mismatch; 10 is a reporting guardrail, not statistical confidence |
| `not run` | Configured model/concurrency/input/output cell has no recorded result |
| `n/a` | Measurement absent; TTFT is always unavailable for non-streaming requests |

Measurements come from each cell's explicitly named archived raw JSON export,
not a directory-wide search that could find stale provider files. Unsupported or
CSV-only exports are reported as missing evidence. Normalized wrapper success
alone cannot make a benchmark valid. Requested output length and tokenizer/server
usage remain distinct; natural early stopping is a limitation for comparing
throughput, not automatically a request failure.

The report shows providers side by side without ranking them. Machine-readable
`comparison_checks` compare the latest retained pass per provider and flag
different or missing matrix settings, different model identities, and limited,
invalid or missing cells. Equal concurrency
and token limits do not prove equal prompts, warmup, model identity, or runtime
settings. Review those retained settings before interpreting a provider comparison.
No expected performance bands or speculative root causes are generated.

This report is an **archive-time snapshot**. The archive task itself and later
cleanup may still be running or pending; final workflow outcomes remain in
`engine/report.json`. A destroy-only archive without benchmark evidence still
produces a report and explicitly states that no benchmark outcome is available.
Existing archives are not changed automatically. Newly built DANTE binaries
produce this report when the archive task runs.

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, skip the task |
| `hostname` | string | `""` | No | Optional NemoClaw host override. If omitted, the task falls back to `ssh.ip_address` or a preceding `provision-nemoclaw-vm` result |
| `user` | string | `""` | No | Optional SSH user override. If omitted, the task falls back to `ssh.user` |
| `output_dir` | string | active report run directory | No | Local bundle output directory. When omitted, the task writes into the parent of the active `engine` report directory |
| `state_dir` | string | `"~/.dante/nemoclaw"` | No | Remote NemoClaw state directory containing task-managed metrics and diagnostics |
| `run_id` | string | report directory name | No | Stable run identifier written to `manifest.json` |
| `backend` | string | inferred | No | Backend label such as `ollama`, `vllm`, or `nim` |
| `agent` | string | inferred | No | Agent label such as `openclaw` or `nemohermes` |
| `model` | string | inferred | No | Model label written to `manifest.json` |
| `benchmark_profile` | string | `""` | No | AIPerf profile label such as `smoke`, `spark-balanced`, `short-comparison`, or `throughput-sweep` |
| `vm_reuse_id` | string | `""` | No | Identifier linking multiple backend runs that reused the same VM |
| `aiperf_artifact_dir` | string | `"~/.dante/nemoclaw/aiperf/artifacts"` | No | Remote directory containing raw AIPerf per-cell artifacts |
| `container_names` | list | `[]` | No | Additional Docker container names to inspect and collect logs for. Runtime deploy results are included automatically |
| `include_remote_artifacts` | boolean | `true` | No | If true, connect over SSH and archive remote NemoClaw metrics, AIPerf artifacts, Docker state, and host snapshots |
| `include_aiperf_artifacts` | boolean | `true` | No | If true, include raw AIPerf artifacts from `aiperf_artifact_dir` |
| `include_docker_logs` | boolean | `true` | No | If true, capture Docker inspect output and logs for known runtime containers |
| `redact_secrets` | boolean | `true` | No | If true, redact configured secrets and common token/password/API-key fields from text artifacts |
| `max_remote_archive_bytes` | integer | `209715200` | No | Maximum decoded remote archive size in bytes. Set to `0` to disable the limit |
| `max_aiperf_artifact_mb` | integer | `512` | No | Maximum remote AIPerf artifact directory size to include. Larger directories are skipped and noted in `telemetry/archive-warnings.txt` |

## Collected Data

The task writes local Dante snapshots:

- `logs/workflow-results-before-archive.json`
- `logs/log-before-archive.json`
- `logs/stats-before-archive.json`
- `logs/engine-report-note.json`

When remote collection is enabled, the task also captures:

- Host state such as `uname`, `/etc/os-release`, `lscpu`, memory, disk, and time
- Before/after archive host snapshots in `environment/host-snapshot-before.json` and `environment/host-snapshot-after.json`
- GPU telemetry through `nvidia-smi` when available
- Listening ports through `ss` or `netstat`
- Docker version, info, containers, images, and volumes
- Parseable Docker container state in `runtime/docker-ps.json`, Docker inspect output and logs for runtime containers, and a normalized `runtime/container-summary.json`
- OpenClaw gateway diagnostics from the OpenShell sandbox, including `runtime/openclaw/gateway.log`, `gateway-pid.txt`, process output, and sandbox container metadata when the sandbox is still running
- OpenClaw OTEL collector output from `~/.dante/nemoclaw/otel`, including `telemetry/openclaw-otel/openclaw-traces.jsonl`, `telemetry/openclaw-otel/collector.log`, and `telemetry/openclaw-otel-collector-metrics.json` when `deploy-nemoclaw` enabled OpenClaw diagnostics
- Runtime metrics for Ollama, vLLM, and NIM
- Deploy metrics for NemoClaw or NemoHermes
- Validation metrics from `validate-nemoclaw`
- Agent task-efficacy metrics, summary, final report, per-scenario request/response JSON, and per-scenario final answer from `agent-eval`
- Deep Code CLI metrics, summary, final report, per-prompt stdout, stderr, prompt text, and result JSON from `validate-nemo-deep-code`
- Raw AIPerf metrics, summary, and per-cell artifacts
- Destroy metrics when destroy tasks have already run

The OpenClaw gateway log is captured from `/tmp/gateway.log` inside the OpenShell sandbox container. When present, its persistent mirror at `/sandbox/.openclaw/logs/gateway-persistent.log` is also saved as `runtime/openclaw/gateway-persistent.log`, preserving earlier gateway history. Native sandbox discovery matches OpenShell ownership, sandbox name, and the default workspace across gateway namespaces; older container names remain supported. Ambiguous matches are skipped with discovery diagnostics. If the workflow destroys the sandbox before `archive-nemoclaw-run`, Dante records a warning in `telemetry/archive-warnings.txt` instead of failing the archive.

OpenClaw OTEL traces are captured from the host-side collector output directory, not from inside the sandbox. If collector startup fails, `collector.log` and `metrics.json` are still archived when present so startup errors are visible in the run bundle. If `deploy-nemoclaw` did not enable OpenClaw diagnostics or the collector produced no files, the `telemetry/openclaw-otel/` directory is simply absent.

The host snapshots are captured at the start and end of the archive task. To capture a true pre-run baseline for a backend, place an `archive-nemoclaw-run` invocation before that backend phase with a distinct `output_dir`, then run another archive invocation after validation, AIPerf, or cleanup.

## Results

| Result | Type | Description |
|--------|------|-------------|
| `hostname` | string | Hostname or IP used for remote collection |
| `user` | string | SSH user used for remote collection |
| `run_id` | string | Run identifier written to `manifest.json` |
| `bundle_dir` | string | Local bundle directory |
| `manifest` | string | Local path to `manifest.json` |
| `timeline` | string | Local path to `timeline.json` |
| `remote_archive_extracted` | boolean | Whether remote artifacts were extracted into the bundle |
| `remote_archive_bytes` | integer | Decoded remote archive size |
| `warnings` | list | Remote collection or artifact-size warnings |

## Examples

### Archive an Ollama Benchmark Run

```yaml
tasks:
  archive-nemoclaw-run:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
    run_when: always
    backend: "ollama"
    agent: "openclaw"
    benchmark_profile: "smoke"
    vm_reuse_id: "ec2-benchmark-suite-2026-06-03"

workflows:
  deploy-nemoclaw-with-ollama:
    - name: deploy-ollama
    - name: connect-nemoclaw-vm
    - name: deploy-nemoclaw
    - name: validate-nemoclaw
    - name: agent-eval
    - name: aiperf
    - name: archive-nemoclaw-run
```

Run locally:

```bash
./src/dante/dante execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --workflow deploy-nemoclaw-with-ollama
```

### Archive After Cleanup While Preserving the VM

```yaml
workflows:
  benchmark-ollama-and-archive-cleanup:
    - name: deploy-ollama
    - name: connect-nemoclaw-vm
    - name: deploy-nemoclaw
    - name: validate-nemoclaw
    - name: agent-eval
    - name: aiperf
    - name: destroy-nemoclaw
    - name: destroy-ollama
    - name: archive-nemoclaw-run
```

This captures cleanup metrics and Docker state after the OpenClaw and Ollama resources were destroyed. The VM is preserved unless `deprovision-nemoclaw-vm` is also included in the workflow.

When a workflow includes `deprovision-nemoclaw-vm`, run `archive-nemoclaw-run`
immediately before deprovision so the VM is still available for remote artifact
collection.
