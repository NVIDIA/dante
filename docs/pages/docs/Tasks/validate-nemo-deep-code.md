# Validate Nemo Deep Code

## Overview

The `validate-nemo-deep-code` task exercises NemoClaw's Deep Code Agent by entering the OpenShell sandbox and invoking the `dcode` CLI in headless mode.

Use it after `deploy-nemoclaw` has onboarded the `langchain-deepagents-code` agent, or one of NemoClaw's aliases such as `dcode`, `deepagents`, or `langchain`. The task does not install or onboard Deep Code itself. It verifies that `dcode` is present in the sandbox, optionally requires `/sandbox/.deepagents/config.toml`, runs one or more `dcode -n` prompts, checks expected output, and writes stdout, stderr, result JSON, summary JSON, metrics JSON, and a final Markdown report.

This is different from `agent-eval` and `aiperf`:

- `validate-nemo-deep-code` measures the terminal coding-agent path through the `dcode` CLI.
- `agent-eval` measures task efficacy through OpenAI-compatible HTTP endpoints.
- `aiperf` measures synthetic latency, throughput, and concurrency for OpenAI-compatible endpoints.

Deep Code does not start a long-running dashboard or API server. Dante enters the sandbox through OpenShell's `sandbox ssh-config` path and invokes `dcode` on demand.

## Configuration

The task configuration is defined under `tasks.validate-nemo-deep-code`.

When `ssh.ip_address` and `ssh.user` are already set, you do not need to repeat `hostname` or `user`. If the workflow includes `provision-nemoclaw-vm`, `deploy-nemoclaw`, or `validate-nemoclaw` before `validate-nemo-deep-code`, the task can infer the host and sandbox from those results.

## Configuration Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `skip` | boolean | `false` | No | When set to `true`, skip the task |
| `hostname` | string | `""` | No | Optional NemoClaw host override. If omitted, the task falls back to `ssh.ip_address` or preceding NemoClaw task results |
| `user` | string | `""` | No | Optional SSH user override. If omitted, the task falls back to `ssh.user` |
| `sudo_password` | string | `""` | No | Optional sudo password override. The task uses it only when OpenShell or sandbox SSH access requires sudo |
| `state_dir` | string | `"~/.dante/nemoclaw"` | No | Remote NemoClaw state directory used to read `deploy.env` and store task artifacts |
| `artifact_dir` | string | `"~/.dante/nemoclaw/nemo-deep-code"` | No | Remote directory where prompts, stdout, stderr, metrics, summaries, and final reports are written |
| `sandbox_name` | string | inferred | No | OpenShell sandbox name. Defaults from validate/deploy results, remote state, or `nemoclaw` |
| `working_dir` | string | `"/sandbox"` | No | Default working directory inside the sandbox for `dcode` |
| `deepagents_config_path` | string | `"/sandbox/.deepagents/config.toml"` | No | Deep Agents Code config path expected inside the sandbox |
| `prompt` | string | smoke prompt | No | Single prompt passed to `dcode -n` when `prompts` is empty |
| `prompts` | list | smoke prompt | No | Headless Deep Code prompts to run |
| `fixture` | map | `{}` | No | Optional sandbox-local fixture copied before prompt runs |
| `timeout_seconds` | integer | `600` | No | Default per-prompt timeout in seconds |
| `repetitions` | integer | `1` | No | Default number of times to run each prompt |
| `parallel_workers` | integer | `1` | No | Maximum number of prompt repetitions to run concurrently |
| `fail_on_prompt_failure` | boolean | `true` | No | If true, fail the task when any prompt repetition exits nonzero or fails output checks |
| `require_deepagents_config` | boolean | `true` | No | If true, require the Deep Agents Code TOML config before running prompts |

### Prompt Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `name` | string | generated | No | Stable prompt name used in artifact paths and metrics |
| `prompt` | string | `""` | Yes | Prompt passed to `dcode -n` |
| `working_dir` | string | task `working_dir` | No | Per-prompt working directory inside the sandbox |
| `timeout_seconds` | integer | task `timeout_seconds` | No | Per-prompt timeout override in seconds |
| `repetitions` | integer | task `repetitions` | No | Per-prompt repetition override |
| `expected_substrings` | list | `[]` | No | Substrings that must appear in stdout or stderr |
| `expected_regex` | list | `[]` | No | Regular expressions that must match stdout or stderr |
| `forbidden_substrings` | list | `[]` | No | Substrings that must not appear in stdout or stderr |
| `forbidden_regex` | list | `[]` | No | Regular expressions that must not match stdout or stderr |

### Fixture Parameters

| Parameter | Type | Default | Required | Description |
|-----------|------|---------|----------|-------------|
| `source` | string | `""` | No | Sandbox-local fixture directory to copy before prompt runs |
| `destination` | string | `"/tmp/dante-nemo-deep-code/fixtures"` when reset is enabled | No | Sandbox-local destination base directory for per-run fixture copies |
| `reset_between_runs` | boolean | `true` | No | If true, copy the fixture into a fresh per-run directory before each prompt repetition |

## Results

| Result | Type | Description |
|--------|------|-------------|
| `hostname` | string | Hostname or IP used for SSH |
| `user` | string | SSH user used for the task |
| `state_dir` | string | Remote state directory |
| `artifact_dir` | string | Remote Deep Code artifact directory |
| `sandbox_name` | string | OpenShell sandbox name used for `dcode` |
| `working_dir` | string | Default sandbox working directory |
| `deepagents_config_path` | string | Config path checked inside the sandbox |
| `prompt_count` | integer | Number of configured prompts |
| `total_runs` | integer | Number of prompt repetitions executed |
| `successful_runs` | integer | Number of prompt repetitions that passed exit-code and output checks |
| `failed_runs` | integer | Number of prompt repetitions that failed exit-code or output checks |
| `repetitions` | integer | Default repetition count used by the run |
| `parallel_workers` | integer | Worker count used by the run |
| `pass_rate` | number | Successful runs divided by total runs |
| `prompt_wall_clock_p50_seconds` | number | p50 wall-clock seconds across prompt repetitions |
| `prompt_wall_clock_p90_seconds` | number | p90 wall-clock seconds across prompt repetitions |
| `wall_clock_seconds` | number | Total measured task wall-clock time |
| `dcode_available` | boolean | Whether `command -v dcode` succeeded inside the sandbox |
| `config_present` | boolean | Whether the Deep Agents config file was present |
| `metrics` | string | Remote path to `metrics.json` |
| `summary` | string | Remote path to `summary.json` |
| `final_report` | string | Remote path to `final-report.md` |

## Artifacts

The task writes these files on the remote host:

```text
~/.dante/nemoclaw/nemo-deep-code/
  config.json
  checks.json
  metrics.json
  summary.json
  final-report.md
  prompts/
    <prompt-name>/
      run-001/
        prompt.txt
        stdout.txt
        stderr.txt
        result.json
```

`archive-nemoclaw-run` copies this directory into the run bundle under `nemo-deep-code/` when the workflow has executed `validate-nemo-deep-code`.

## Examples

### Deploy And Validate Deep Code With Ollama

```yaml
tasks:
  deploy-nemoclaw:
    inference_provider: "ollama"
    inference_model: "qwen3:8b"
    sandbox_name: "nemoclaw"

  validate-nemo-deep-code:
    working_dir: "/sandbox"
    repetitions: 3
    parallel_workers: 1
    prompts:
      - name: "repo-summary"
        prompt: "Summarize this repository in five bullets."
        timeout_seconds: 300
        expected_substrings:
          - "repository"

workflows:
  deploy-nemo-deep-code-with-ollama:
    - name: deploy-ollama
    - name: connect-nemoclaw-vm
    - name: deploy-nemoclaw
      config:
        agent_name: "langchain-deepagents-code"
    - name: validate-nemo-deep-code
    - name: archive-nemoclaw-run
```

Run locally:

```bash
DANTE_GLOBAL_BLOCKONEXIT=never \
./src/dante/dante execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml --workflow deploy-nemo-deep-code-with-ollama
```

### Benchmark Against A Fixed Sandbox Fixture

```yaml
tasks:
  validate-nemo-deep-code:
    fixture:
      source: "/sandbox/fixtures/deep-code-smoke"
      destination: "/tmp/dante-nemo-deep-code/fixtures"
      reset_between_runs: true
    repetitions: 5
    parallel_workers: 2
    prompts:
      - name: "plan-edit-test"
        prompt: "Inspect the repository, make the minimal fix, and run the available tests."
        timeout_seconds: 900
        expected_regex:
          - "test(s)? passed|passing"
        forbidden_regex:
          - "Traceback|UnhandledPromiseRejection"
```

With `reset_between_runs: true`, each prompt repetition runs in a fresh copy of the fixture under `destination/<prompt>-run-###`.

### Smoke Test An Existing Deep Code Sandbox

```yaml
tasks:
  validate-nemo-deep-code:
    sandbox_name: "nemoclaw"
    prompt: "Reply exactly: NEMO_DEEP_CODE_OK"
```

Run only the task:

```bash
DANTE_GLOBAL_BLOCKONEXIT=never \
./src/dante/dante execute --workspace "$HOME/nemoclaw_workspace" --config dante-ollama-nemoclaw.yaml validate-nemo-deep-code
```

## Notes

NemoClaw configures Deep Agents Code to use NemoClaw-managed OpenAI-compatible inference, usually through `https://inference.local/v1`, and writes a placeholder API key such as `DEEPAGENTS_CODE_OPENAI_API_KEY=nemoclaw-managed-inference`. Dante does not read or write real inference credentials for `dcode`; it only invokes the wrapped CLI inside the existing NemoClaw/OpenShell boundary.
