---
name: exercise-nemoclaw-workflows
description: Create and exercise DANTE NemoClaw workspaces for DGX Spark or cloud VM targets. Use when an agent must generate workspace files such as dante-ollama-nemoclaw.yaml, dante-vllm-nemoclaw.yaml, dante-nim-nemoclaw.yaml, dante-ollama-nemohermes.yaml, dante-vllm-nemohermes.yaml, dante-nim-nemohermes.yaml, .env, .nemoclaw_env, and README.md, select Ollama, vLLM, NIM, validation, agent-eval, validate-nemo-deep-code, destroy, AWS SSM-backed provision, deprovision, connect, or AIPerf workflows, run the dante-local-run container against that workspace, and analyze the resulting reports.
---

# Exercise NemoClaw Workflows

Use this skill to turn an operator request into a runnable DANTE workspace for NemoClaw, then execute the matching containerized DANTE workflow and inspect the report output.

For standard workspaces, generate files with `scripts/generate_workspace.py` instead of recreating YAML from memory. Supported deterministic profiles are `spark1`, `spark2`, and `csp`; the script writes `dante.yaml` as the default OpenClaw all-provider config, six provider-plus-agent config files (`dante-<ollama|vllm|nim>-<nemoclaw|nemohermes>.yaml`), two all-provider config files (`dante-all-nemoclaw.yaml` and `dante-all-nemohermes.yaml`), two demo all-provider config files (`dante-demo-all-nemoclaw.yaml` and `dante-demo-all-nemohermes.yaml`), six provider-specific demo config files (`dante-demo-<ollama|vllm|nim>-<nemoclaw|nemohermes>.yaml`), two legacy Ollama demo aliases (`dante-demo-nemoclaw.yaml` and `dante-demo-nemohermes.yaml`), `.env`, `.nemoclaw_env`, `README.md`, and `credentials.sh` for CSP. Fresh generation writes credential placeholders only; `--force` preserves the existing workspace's secret and runtime files without rendering their values into YAML or README output. The provider-specific NemoClaw demo configs also include DeepCode demo workflows named `deploy-nemo-deep-code-with-<provider>`. CSP workspaces use top-level `aws.profile` plus a host-mounted `$HOME/.aws` directory, not a workspace AWS env file.

Generated workspaces track the NemoClaw `main` branch. DANTE installs from the selected source checkout and records its resolved commit in the deploy log and remote `deploy.env`. Preserve that revision when reporting installation failures because `main` can advance between runs.

When the skill is needed outside the Dante container, export only the NemoClaw skill collection into the target workspace:

```bash
docker run --rm \
  -v "$HOME/nemoclaw_workspace_csp:/out/workspace" \
  dante-local-run \
  skills export nemoclaw --workspace /out/workspace
```

This writes `skills/nemoclaw/exercise-nemoclaw-workflows/` under the mounted workspace. A local agent can then read that exported skill and run `skills/nemoclaw/exercise-nemoclaw-workflows/scripts/generate_workspace.py` from the host before starting a second Dante container for the actual workflow run.

Read `references/workspace-and-workflows.md` only when customizing beyond those profiles or when you need details about env-file handling, SSH/SSM access, workflow selection, or report triage.

When the request mentions performance, benchmarking, AIPerf, latency, throughput, concurrency, token lengths, cross-runtime comparisons, or asks what benchmark results mean, also read `references/performance-profiles.md`. Select an explicit AIPerf profile before the run and use its interpretation guidance after the run. Generated standard workspaces default to the `spark-balanced` profile so Spark all-provider OpenClaw/Hermes workflows produce useful low-concurrency data without turning every run into a deep stress test; use the smoke profile only when the operator needs a quick wiring check, use short comparison only for faster iterative runs that still need concurrency 10, and use throughput sweep or full matrix only when the operator accepts the longer runtime. Generated deploy workflows also run `agent-eval` before AIPerf so every run has a lightweight task-efficacy result in addition to synthetic throughput metrics.

When generating or updating a workspace for a run that includes AIPerf, ask the operator which AIPerf profile to apply unless they already specified one. Use the profile name with `scripts/generate_workspace.py --aiperf-profile <profile>`.

Available AIPerf profiles:

| Profile | Use when | Matrix |
| --- | --- | --- |
| `smoke` | Fast wiring check only | `concurrency: [1]`, `input_tokens: [20]`, `output_tokens: [8]`, `request_count: 1`, `warmup_requests: 0`, `timeout_seconds: 300`, `endpoint_timeout_seconds: 300` |
| `demo` | Generated provider-specific and demo-all workflows | `concurrency: [1]`, `input_tokens: [32]`, `output_tokens: [16]`, `request_count: 1`, `warmup_requests: 0`, `endpoint_timeout_seconds: 300`, `header_proxy_timeout_seconds: 300`, direct and agent targets, non-streaming |
| `spark-balanced` | Default Spark-friendly benchmark | `concurrency: [1, 2, 5]`, `input_tokens: [200]`, `output_tokens: [128]`, `request_count: 20`, `warmup_requests: 1`, `timeout_seconds: 1800`, `endpoint_timeout_seconds: 900` |
| `short-comparison` | Faster iterative provider comparison | `concurrency: [1, 5, 10]`, `input_tokens: [200]`, `output_tokens: [128]`, `request_count: 30`, `warmup_requests: 2`, `timeout_seconds: 1800`, `endpoint_timeout_seconds: 900` |
| `latency-shape` | Prompt-length sensitivity | `concurrency: [1]`, `input_tokens: [200, 1000, 4000]`, `output_tokens: [128]`, `request_count: 10`, `warmup_requests: 1`, `timeout_seconds: 1200`, `endpoint_timeout_seconds: 900` |
| `throughput-sweep` | Deeper load-scaling benchmark | `concurrency: [1, 2, 5, 10, 25, 50]`, `input_tokens: [200]`, `output_tokens: [128]`, `request_count: 50`, `warmup_requests: 2`, `timeout_seconds: 1800`, `endpoint_timeout_seconds: 1200` |
| `long-context-output` | Longer prompt or longer generation behavior | `concurrency: [1, 5]`, `input_tokens: [1000, 4000]`, `output_tokens: [128, 512]`, `request_count: 10`, `warmup_requests: 1`, `timeout_seconds: 3600`, `endpoint_timeout_seconds: 1800` |
| `full-matrix` | Overnight or publication-quality broad sweep | `concurrency: [1, 2, 5, 10, 25, 50]`, `input_tokens: [200, 1000, 4000]`, `output_tokens: [128, 512]`, `request_count: 50`, `warmup_requests: 2`, `timeout_seconds: 3600`, `endpoint_timeout_seconds: 1800` |

Generated non-demo profiles also set `endpoint_type: "chat"`, `streaming: true`, `header_proxy_timeout_seconds: 300`, `extra_args: ["--no-server-metrics"]`, and `fail_on_benchmark_error: false`. The generated demo profile deliberately sets `streaming: false`, keeps both the direct provider and agent targets, and avoids pulling the AIPerf image. With `fail_on_benchmark_error: false`, AIPerf is best-effort: failures are preserved in metrics and reports, but the workflow continues to archive and later provider tasks.

If strict output-token comparability is required, ask whether to add the fixed-output modifier from `references/performance-profiles.md` after choosing the base profile. Do not apply fixed-output controls by default.

## Operating Rules

- Generated OpenClaw workspaces explicitly set `deploy-nemoclaw.openclaw_cli_admin_policy: "managed-local-cli"` for unattended deployment. Running that configuration authorizes the required `operator.admin` upgrade only for the sandbox primary CLI whose device ID and public key match the native pending request. The task records safe approval metadata and uses native exact-request approval. Preserve this policy in generated workflows; use `manual` when the operator requires review. Do not extend it to browser devices, unrelated identities, broader scopes, or bulk approvals. Destroy removes identities and grants; the policy verifies the replacement identity on redeploy. Older containers without this setting retain manual approval behavior.

- Generated Spark destroy workflows archive before deleting runtime state and preserve
  agent images, the cleaned Git checkout and dedicated installer downloads. Explicit
  `purge-nemoclaw-with-*`/`purge-nemoclaw-all` (or NemoHermes equivalents) additionally
  remove agent images, checkout and `/var/cache/dante/nemoclaw`. Provider model volume
  removal remains opt-in; shared BuildKit caches are never globally pruned. CSP destroy
  deprovisions the VM and cannot preserve host-local caches.
- Do not preserve `.nemoclaw` or `.openclaw` wholesale as caches: identities, credentials,
  sessions and pairing approvals must be removed by destroy. A new deployment requires
  fresh pairing. Redeploy still runs upstream installation and security checks.

- Keep secrets out of provider YAML files, `README.md`, and chat output. Put SSH, sudo, NVIDIA, NGC, Hugging Face, CSP, or provider credentials in `.env` or `.nemoclaw_env`.
- For cloud-provider credentials, keep generated YAML provider-neutral and selector-based. CSP/AWS workspaces should use top-level `aws.profile`, `aws.region`, `aws.sdk_load_config`, and `aws.shared_config_file` with the host `$HOME/.aws` directory mounted to `/root/.aws` in the Dante container; this keeps AWS SSO and CLI caches available. Do not generate workspace-local `.aws_credentials` env files for new workspaces. The standard CSP profile uses `aws.profile: "default"`; users can select another profile available in their mounted config. Future GCP and Azure provisioning should follow the same pattern: mount the provider config store, then put only project/account/subscription selectors in `dante.yaml`.
- For Ollama workspaces, bind the host publish to `127.0.0.1:11434` and let NemoClaw manage authenticated sandbox proxy access. Current upstream rejects wildcard-bound Ollama.
- For Ollama workspaces, use `nemotron-3-nano:30b` with tokenizer `nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B-NVFP4` as the standard DGX Spark baseline. The CSP `g5.4xlarge` profile must instead use `nemotron-3-nano:4b` with the standard `gpt2` tokenizer for AIPerf; the 30B image does not fit the instance's 24 GB A10G and causes NemoClaw to select a non-Nemotron fallback, while the custom 4B Hugging Face tokenizer is not reliably loadable by AIPerf. Set `deploy-nemoclaw.ollama_require_tools: false` for generated Ollama/Nemotron configs because these models pass chat completion validation but may not satisfy NemoClaw's strict structured tool-call probe. DANTE patches the cloned NemoClaw source before build so `NEMOCLAW_OLLAMA_REQUIRE_TOOLS=0` also relaxes the later strict chat-completions tool-call probe for affected refs. Keep `deploy-nemoclaw.openclaw_provider_timeout_seconds` at 300 so OpenClaw does not use its short default upstream timeout for slow local providers.
- Keep the DGX Spark vLLM default at a 65,536-token model length and 0.80 GPU-memory utilization. The CSP `g5.4xlarge` profile uses an 8,192-token model length and 0.90 utilization so the 9B BF16 weights and runtime caches fit the 24 GB A10G during smoke validation.
- The `deploy-nim` task intentionally has no built-in `image` or `model_name` default. Every generated or custom NIM workspace must set both fields explicitly for the target hardware and CPU architecture. Keep `nim_served_model_name`, `deploy-nemoclaw.inference_model`, `deploy-nemohermes.inference_model`, and direct NIM AIPerf model/tokenizer mappings aligned with that selection. Never rely on task code to choose a NIM model.
- Use the DGX Spark NIM variant only on Spark profiles. The generator must write the Spark-specific image and model into every Spark YAML. The CSP `g5.4xlarge` profile must write the x86 `nvidia/nvidia-nemotron-nano-9b-v2:1.12.2` image with `model_name: "nvidia/nvidia-nemotron-nano-9b-v2"`, `NIM_MAX_NUM_SEQS=4`, and `NIM_MAX_MODEL_LEN=131072`, matching NVIDIA's A10G guidance.
- In CSP all-provider workflows, archive each provider pass and stop the previous inference runtime before starting the next one. Keep the agent deployment until the VM is deprovisioned so the scheduled workflow does not spend time rebuilding identical agent images between passes; each deploy step must still rewrite the active provider and model mapping. Spark workflows may explicitly destroy and recreate the agent between passes because the host remains after the workflow completes.
- For NIM workspaces on DGX Spark, have the generator write the Spark-specific Nemotron Nano selection into the YAML: `nvcr.io/nim/nvidia/nvidia-nemotron-nano-9b-v2-dgx-spark:1.0.0-variant`, `model_name: "nvidia/nvidia-nemotron-nano-9b-v2"`, `nim_served_model_name: "nvidia/nvidia-nemotron-nano-9b-v2"`, tokenizer `nvidia/NVIDIA-Nemotron-Nano-9B-v2`, `startup_timeout_seconds: 3600`, `max_retries: 2`, and `retry_duration: 30s`. Set `nim_served_model_name` to the same alias used by `deploy-nemoclaw.inference_model`, `deploy-nemohermes.inference_model`, and direct NIM AIPerf targets. Do not use Nemotron 3 Ultra or Nemotron 3 Super as local Spark NIM defaults; use those only when the selected hardware/profile has been verified.
- For hosted inference workspaces, generate separate NVIDIA-hosted provider configs without local runtime deploy tasks in the selected workflows: `dante-nvidia-hosted-*.yaml`. NVIDIA-hosted uses `inference_provider: "nvidia"` and `NVIDIA_API_KEY`. Keep hosted providers out of `dante-all-*.yaml` so all-provider local validation does not consume hosted API tokens unexpectedly.
- For Qwen NIM compatibility workspaces, do not use `reasoning_effort:none`; the NIM endpoint rejects that value. Configure both direct NIM and OpenClaw/Hermes-over-NIM AIPerf targets with `request_body_overrides.chat_template_kwargs.enable_thinking: false` so requests return assistant `content` instead of reasoning-only output.
- For vLLM workspaces, use `nvidia/NVIDIA-Nemotron-Nano-9B-v2` as the standard Spark-safe Nemotron demo served model. Configure it with `deploy-vllm.image: "vllm/vllm-openai:nightly"`, `deploy-vllm.vllm_args.model: "nvidia/NVIDIA-Nemotron-Nano-9B-v2"`, `served_model_name` matching the model, `tensor_parallel_size: 1`, `trust_remote_code: true`, `gpu_memory_utilization: 0.80`, `max_model_len: 65536`, `max_num_seqs: 8`, `max_num_batched_tokens: 4096`, `enable_chunked_prefill: true`, `enable_prefix_caching: true`, `mamba_ssm_cache_dtype: "float32"`, `enable_auto_tool_choice: true`, and `tool_call_parser: "qwen3_coder"`. The 65,536-token cap satisfies Hermes Agent's minimum context check while remaining below the model's supported context. The parser name is vLLM's built-in compatibility identifier for the Nemotron Nano tool-call format; it does not select or serve a Qwen model. OpenClaw sends `tool_choice: auto`, so the parser and automatic tool-choice settings are required for agent requests. Do not use 120B Super/Ultra vLLM defaults on DGX Spark unless the selected host has been verified to fit the model.
- Specify model and runtime settings independently for each task that consumes them. Do not rely on `deploy-ollama`, `deploy-vllm`, or `deploy-nim` results to fill model fields for `deploy-nemoclaw`, `deploy-nemohermes`, or `aiperf`.
- When selecting or changing a model, explicitly align the applicable task blocks: `deploy-ollama.preload_models`, `deploy-vllm.vllm_args.model`, `deploy-nim.image` and `deploy-nim.model_name`, `deploy-nemoclaw.inference_provider` / `inference_model` / `inference_endpoint_url`, `deploy-nemohermes.inference_provider` / `inference_model` / `inference_endpoint_url`, and `aiperf.targets` / `tokenizers`.
- Keep provider-plus-agent configs in the same workspace: `dante-ollama-nemoclaw.yaml`, `dante-vllm-nemoclaw.yaml`, `dante-nim-nemoclaw.yaml`, and `dante-nvidia-hosted-nemoclaw.yaml` for OpenClaw/NemoClaw; use the matching `*-nemohermes.yaml` files for NemoHermes. Use provider-specific demo configs (`dante-demo-<ollama|vllm|nim>-<nemoclaw|nemohermes>.yaml`) for short demo-profile runs; `dante-demo-nemoclaw.yaml` and `dante-demo-nemohermes.yaml` remain Ollama aliases. DeepCode demo workflows live in the provider-specific NemoClaw demo configs, for example `execute --workspace /workspace --config dante-demo-vllm-nemoclaw.yaml --workflow deploy-nemo-deep-code-with-vllm`. Use Dante's `--config <file-name>` flag to select one, for example `execute --workspace /workspace --config dante-vllm-nemoclaw.yaml --workflow deploy-nemoclaw-with-vllm`.
- Keep generated configs structurally aligned. Shared task blocks, ports, retry controls, archive behavior, credentials files, and lifecycle tasks should match inside a workspace; only the selected provider/model/endpoint, active AIPerf targets, and provider/agent-scoped workflow names should differ. Hosted provider workflows intentionally omit `deploy-ollama`, `deploy-vllm`, `deploy-nim`, and matching runtime destroy tasks.
- Generated workspaces should also include `dante-all-nemoclaw.yaml` and `dante-all-nemohermes.yaml`. These files use workflow-step `config:` overrides to run one continuous all-provider workflow across Ollama, vLLM, and NIM on the same VM for OpenClaw or Hermes. Generated NemoClaw workspaces omit `deploy-openshell` and `destroy-openshell`; NemoClaw installs and owns OpenShell. OpenClaw/NemoClaw deploy workflows rely on `deploy-nemoclaw` to start the task-managed OTEL collector by default and pass `NEMOCLAW_OPENCLAW_OTEL*` into NemoClaw onboarding. NemoHermes workflows do not enable this OpenClaw-specific collector path by default. Spark all-provider OpenClaw deploy workflows run `connect-nemoclaw-vm` once, archive after each provider pass, destroy the active runtime and agent state between passes, and leave the Spark VM intact. CSP all-provider OpenClaw deploy workflows run `provision-nemoclaw-vm`, `connect-nemoclaw-vm`, archive after each provider pass, destroy only the previous runtime before the next runtime provider, and end with `deprovision-nemoclaw-vm`; they do not run per-agent destroy tasks because VM deprovision removes the final state. Each file should also include `destroy-nemoclaw-all` or `destroy-nemohermes-all` as an interrupted-run cleanup workflow; Spark cleanup destroys all runtime providers and the matching agent state while leaving the VM intact, and CSP cleanup archives available state before deprovisioning the VM.
- Generated workspaces must benchmark both the selected direct provider endpoint and the active agent layer. Include exactly one direct target for the selected provider (`ollama-direct` at `http://127.0.0.1:11434/v1`, `vllm-direct` at `http://127.0.0.1:8000/v1`, `nim-direct` at `http://127.0.0.1:8000/v1`, or the hosted provider's HTTPS endpoint) with `group: "direct"`. Local direct targets should use `require_models_available: true`; hosted direct targets can use `require_models_available: false` because hosted catalogs may advertise aliases differently. Also include exactly one agent target: NemoClaw configs use `aiperf.targets.openclaw-agent` with `base_url: http://127.0.0.1:18789/v1`, `models: ["openclaw/default"]`, OpenClaw auth headers using `${OPENCLAW_GATEWAY_TOKEN}`, and target `provider` / `tokenizer` values matched to the selected provider model. NemoHermes configs use `aiperf.targets.hermes-agent` with `base_url: http://127.0.0.1:8642/v1`, `Authorization: Bearer ${HERMES_API_SERVER_KEY}`, `models` set to the selected provider model, and target `provider` / `tokenizer` values matched to that provider. Set `skip_unreachable_targets: false` so both targets must be reachable, while `fail_on_benchmark_error: false` keeps the demo focused on transport and execution viability.
- Keep direct provider and agent targets side by side because the direct runtime can succeed while OpenClaw/Hermes fails. Typical agent-only failure causes include auth/header injection, gateway routing, sandbox egress policy, model aliasing, streaming translation, response-shape normalization, tool metadata handling, and agent timeout behavior.
- Use direct-only AIPerf `runtime` / `openai_base_url` / `models` only when the operator explicitly asks to bypass the agent layer entirely. The known exception is local vLLM/NIM onboarding through Dante's sandbox-facing proxy: leaving `deploy-nemoclaw.inference_endpoint_url` or `deploy-nemohermes.inference_endpoint_url` empty intentionally consumes the runtime deploy result to build that proxy, but `inference_model` must still be explicit.
- After any DANTE run that includes `agent-eval`, inspect `agent-eval/metrics.json`, `agent-eval/summary.json`, and `agent-eval/final-report.md` in the archived bundle. Report `successful_runs`, `failed_runs`, `quality_score`, `wall_clock_seconds`, scenario-level `time_to_first_token`, token usage when present, `required_facts_found`, missing facts, and `hallucination_flags`. Treat this as a task-efficacy signal, not a latency/throughput benchmark.
- After any DANTE run that includes `validate-nemo-deep-code`, inspect `nemo-deep-code/metrics.json`, `nemo-deep-code/summary.json`, `nemo-deep-code/final-report.md`, and per-prompt stdout/stderr artifacts in the archived bundle. Report prompt count, total runs, successes, failures, pass rate, p50/p90 prompt wall time, wall-clock time, whether `dcode` was available, whether the Deep Agents config was present, and the relevant per-prompt stdout/stderr excerpts. Treat this as a terminal coding-agent exercise, not an OpenAI endpoint benchmark.
- After any DANTE run that includes `aiperf`, the agent that invoked the run must analyze the newest run bundle before giving a final answer. Exclude newer destroy-only bundles when the operator asks for performance findings. Check `bundle-check.json` first; if its status is `incomplete` or `unsafe`, report the missing, unparseable, or secret-scan findings before interpreting performance. Parse `manifest.json`, `timeline.json`, `runtime/container-summary.json`, `agent-eval/metrics.json` when present, `benchmark/aiperf-summary.json`, `benchmark/aiperf-metrics.json`, and each raw `benchmark/aiperf-artifacts/**/profile_export_aiperf.json` or `.csv` file. Do not treat the wrapper task's `status: success` as a valid benchmark by itself; verify that latency, throughput, token, and error fields are present in the raw AIPerf output. If raw exports contain benchmark errors or metrics are null/missing, state that the run is not a valid latency/throughput comparison even if the Dante task completed.
- For all-provider workflows, summarize every provider pass that has retained AIPerf artifacts and explicitly list missing providers. If the final run bundle only retained the last provider's AIPerf summary, say so and use deploy/runtime metrics only as supporting context, not as benchmark results for the missing providers.
- Document the SSH access mode for every workspace. DGX Spark targets usually use `ssh.user` plus password auth from `.env`; provisioned EC2 targets usually use `ubuntu` plus a workspace-generated or operator-provided SSH key. For private EC2 hosts, document whether DANTE will use its provision-managed `aws-ssm` tunnel or an operator-managed path such as VPN/Tailscale, bastion, or EC2 Instance Connect Endpoint.
- For provisioned EC2 workspaces, include the manual interactive SSH recipe in the workspace README: `docker exec -it <dante-container> /bin/bash`, then `ssh -i /workspace/.dante/ssh/nemoclaw-spark_id_ed25519 -p <ssm-local-port> -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new ubuntu@127.0.0.1`. If the SSM local port is no longer listening, document the matching `aws ssm start-session` command using the latest report's instance id, region, and local port.
- Create both `.env` and `.nemoclaw_env` when the run command uses `--env-file` for them. An empty `.nemoclaw_env` is valid for Docker, but do not point `tasks.deploy-nemoclaw.nemoclaw_credentials_file` at it unless it contains real `KEY=VALUE` credentials.
- Do not copy runtime artifacts between unrelated workspaces. Exclude `reports`, failure artifacts, logs, Docker cache directories, and generated provider state; preserve `.dante/ssh` only when intentionally continuing or deprovisioning the same AWS EC2 VM.
- Generate NemoClaw runtime workspaces outside `ci/workspaces`, with `global.exec_mode: "standard"`. Use `dry-run` only in validation copies. Keep `global.block_on_exit: "always"` and the Visualizer enabled with bind address `0.0.0.0`; publish its YAML port on host `127.0.0.1`. Do not override block-on-exit in Docker commands. The workflow container retains its Visualizer after execution.
- Name Docker containers after the workspace/profile only. Use `dante-local-run-spark1`, `dante-local-run-spark2`, or `dante-local-run-csp` for all NemoClaw/OpenClaw, NemoHermes, custom task sequence, and destroy runs in that workspace; do not append agent, workflow, or custom suffixes.
- Make generated provider YAML files readable. The generator already adds standard task comments before each task config block, with blank lines between task config blocks. Define workflows as compact comma-separated task-name rows scoped to the selected provider. Do not create one-task workflow aliases; use `--task <task-name>` for single-task execution. If hand-editing custom YAML, preserve that style.
- Set task-control retry fields on `validate-nemoclaw`, `agent-eval`, `validate-nemo-deep-code` when present, `aiperf`, and `archive-nemoclaw-run`: `max_retries: 3`, `min_successes: 1`, and `retry_duration: 10s`. Set `run_when: always` only on `archive-nemoclaw-run` so bundle collection still runs after an earlier task fails.
- Keep generated named workflows limited to the provider NemoClaw deploy/destroy, NemoHermes deploy/destroy, and Deep Code deploy/destroy paths: `deploy-nemoclaw-with-ollama`, `destroy-nemoclaw-with-ollama`, `deploy-nemohermes-with-ollama`, `destroy-nemohermes-with-ollama`, `deploy-nemo-deep-code-with-ollama`, `destroy-nemo-deep-code-with-ollama`, and the matching `vllm` and `nim` variants. NVIDIA-hosted workflows should name both the hosted provider and the agent path explicitly: `deploy-nvidia-hosted-nemoclaw`, `deploy-nvidia-hosted-hermes`, and `deploy-nvidia-hosted-deepcode`, with matching `destroy-nvidia-hosted-*` workflows. For CSP workspaces, those named workflows must include `provision-nemoclaw-vm` first so blank host fields are filled from the provision result and the process-scoped SSM tunnel is available; destroy workflows should run `archive-nemoclaw-run` before `deprovision-nemoclaw-vm`.
- In NemoClaw and NemoHermes provider workflows, run `validate-nemoclaw` after the deploy task, then `agent-eval`, then `aiperf`, then `archive-nemoclaw-run`. `agent-eval` should run one or more deterministic task-efficacy scenarios with `fail_on_eval_failure: false` by default so quality findings are archived without blocking AIPerf or cleanup. `deploy-nemoclaw` owns OpenClaw diagnostics OTEL startup by default, so do not add a separate collector step. `validate-nemoclaw.agent_name` should stay `auto` so it validates OpenClaw-specific APIs for `deploy-nemoclaw` runs and checks/proxies the native NemoHermes dashboard for `deploy-nemohermes` runs. Keep both `global.visualizer.openclaw_proxy` and `global.visualizer.hermes_proxy` configured on separate local ports; Dante should publish only the OpenClaw dashboard link for OpenClaw runs and only the NemoHermes dashboard link for Hermes runs.
- For Deep Code workflows, set `deploy-nemoclaw.agent_name: "langchain-deepagents-code"` or a documented NemoClaw alias, disable `openclaw_otel_enabled`, avoid OpenClaw-specific policy presets, then run `validate-nemo-deep-code` after `deploy-nemoclaw` and before `archive-nemoclaw-run`. Do not add `validate-nemoclaw`, `agent-eval`, or `aiperf` to that Deep Code workflow unless the requested sandbox also exposes the corresponding OpenAI-compatible API endpoint.
- Prefer those named workflows for common runs. For one-off custom task ordering, pass the explicit task sequence through the container command with the matching provider/agent config, for example `execute --workspace /workspace --config dante-ollama-nemoclaw.yaml provision-nemoclaw-vm deploy-ollama connect-nemoclaw-vm deploy-nemoclaw validate-nemoclaw agent-eval aiperf archive-nemoclaw-run`, instead of adding more aliases to a provider YAML file.
- Confirm before running destructive destroy or deprovision workflows unless the user has explicitly requested cleanup.

## Workflow

1. Identify the workspace path, target host, SSH user, SSH auth mode, SSH transport (`direct`, `aws-ssm`, or operator-managed tunnel), runtime provider, model, dashboard port, and whether the host is already provisioned.
2. Generate or update workspace files. For `spark1`, `spark2`, or `csp`, run:

   ```bash
   python3 src/dante/tasks/nemoclaw/skills/exercise-nemoclaw-workflows/scripts/generate_workspace.py --profile <spark1|spark2|csp> --aiperf-profile <profile> --output <workspace> --force
   ```

   For custom workspaces, use the provider configuration matrix and task comments in `references/workspace-and-workflows.md` so every task block has the model, endpoint, tokenizer, workflow ordering, and explanation it needs. If the runtime is NIM, resolve and pin the NIM image tag before writing the NIM config files. If AIPerf is enabled, choose and document a performance profile, and set direct-plus-agent targets and tokenizers explicitly.
3. Generate NemoClaw runtime and validation workspaces outside `ci/workspaces` (for example under `/tmp`). After generator changes, refresh the public examples with `scripts/generate_examples.py`; do not recreate a checked-in NemoClaw CI workspace.
4. Select the smallest workflow that exercises the requested path.
5. Run `dante-local-run` with the workspace mounted at `/workspace`.
6. Analyze the newest `reports/<run>/engine` files, especially `report.json`, `log.json`, and `stats.json`.
7. If `agent-eval` ran, inspect the archived `agent-eval` metrics and report whether the agent completed the configured task, which required facts were found or missing, whether hallucination flags fired, and how long the task took.
8. If AIPerf ran, inspect the `archive-nemoclaw-run` bundle and raw `profile_export_aiperf.json` artifacts. State whether the run was a smoke check or benchmark, summarize successful and failed provider passes, include latency/throughput/error results where present, and call out comparability caveats.
9. Report the root cause, OpenClaw dashboard links when the OpenClaw path was used, task-efficacy summary, benchmark summaries, and cleanup state without exposing secrets.

## Benchmark Summary

When AIPerf artifacts are present, include a concise benchmark summary in the final response:

- Run context: workspace, run id, workflow, agent (`openclaw` or `hermes`), provider(s), model(s), GPU type/count, AIPerf image/version, and benchmark profile.
- Agent efficacy: if `agent-eval` artifacts are present, report scenario count, successes, failures, average `quality_score`, total `wall_clock_seconds`, scenario `time_to_first_token` when available, required facts found/missing, and hallucination flags before the synthetic performance table.
- Matrix: endpoint type, streaming mode, concurrency, request count, input tokens, output tokens, tokenizer, and whether this is a smoke run or a benchmark run.
- Provider table: provider, target, model, status, error count, request latency p50/p90/p99, TTFT p50/p90/p99, inter-token latency p50/p90/p99, request throughput, output tokens/sec, output token count behavior, and notes.
- Visualizer analysis table: when writing `reports/<run-id>/analysis/perf-summary.html`, make the first AIPerf table a compact primary-cell table with columns `Run`, `Target`, `Conc.`, `Status`, `Failed req.`, `Req/s`, `Out tok/s`, `Tok/s/user`, `p50 latency`, `p90 latency`, `p50 TTFT`, and `p90 TTFT`. Use the workspace/run label in `Run` such as `Spark1`, `Spark2`, or the provider pass name. Include only targets configured in the archived workflow's AIPerf summary or task config; do not synthesize `ollama-direct`, `openclaw-agent`, or `hermes-agent` rows merely because they are useful comparison targets. If a configured primary target is present in the archived target list but has no result row, render that configured target as `not run` with `n/a` metrics. For streaming profiles title it `Primary Streaming AIPerf Cells`; for non-streaming profiles title it `Primary AIPerf Cells` and state the streaming mode in the subtitle. In the visualizer iframe, start the HTML body with this table inside a white card; do not repeat the manifest title above it. Match the visualizer style with a muted gray table header, thin row separators, dense padding, bold row text, and rounded green/yellow/red status pills. Preserve raw normalized AIPerf fields in a secondary minutiae table below this compact table.
- Expected range table: for the most important observed values, include an `Expected range` column or a companion latency table. Treat ranges as health bands, not hard SLAs. Base them on the exact model, runtime, GPU, profile, and prior same-workspace/same-host runs when available; otherwise label them as heuristic expectations. Include expected ranges for output tokens/sec, output sequence length, p50 request latency, and p50 TTFT. Mark values as `not comparable` when output length, model family, tokenizer, request count, streaming mode, or fixed-output settings differ.
- Validity notes: missing provider artifacts, null metrics, raw `error_summary` entries, output-token mismatch warnings, single-request limitations, timeout events, and any deploy/validation warnings that affect comparability.
- Conclusion: whether the run is a valid benchmark comparison, a smoke validation only, or an invalid benchmark, plus the most likely next action.

For all-provider runs, compare Ollama, vLLM, and NIM only when all three providers have retained AIPerf artifacts with non-null latency/throughput metrics. If only one provider's final AIPerf summary is available, present that result and state that the bundle is incomplete for cross-provider comparison.

Use this report shape when the operator asks for a perf summary:

```markdown
Latest usable perf run: `<run-id>` (`<workflow>`). Excluded `<run-id>` because it was destroy-only.

| Target | Model | Observed C10 output tok/s | Expected range | Output length behavior | Expected range | Finding |
| --- | --- | ---: | ---: | --- | --- | --- |
| `vllm-direct` | `<model>` | `<value>` | `<range>` | avg `<tokens>` | `<range>` | Healthy, degraded, invalid, or not comparable. |

| Target | Observed C10 p50 latency | Expected range | Observed C10 p50 TTFT | Expected range | Finding |
| --- | ---: | ---: | ---: | ---: | --- |
| `vllm-direct` | `<value>` | `<range>` | `<value>` | `<range>` | Healthy, degraded, invalid, or not comparable. |
```

When publishing visualizer HTML, the primary-cell table should use this shape:

```markdown
| Run | Target | Conc. | Status | Failed req. | Req/s | Out tok/s | Tok/s/user | p50 latency | p90 latency | p50 TTFT | p90 TTFT |
| --- | --- | ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Spark1 | `nim-direct` | 1 | success | 0 | 0.332 | 42.50 | 42.50 | 2.97 s | 3.37 s | 2.97 s | 3.37 s |
```

Call out direct-provider versus agent-layer behavior explicitly. Direct provider success with agent-layer failure is a key result, not a contradiction. If the agent path reports `Unsupported OpenAI object type: None`, null metrics, or AIPerf timeouts, report it as an agent/API compatibility problem and do not compare its throughput to direct-provider throughput as if it were healthy.

## Common Run Command

```bash
export WORKSPACE="$HOME/nemoclaw_workspace_spark1"

run_dante_exec () {
  local config="$1"
  shift
  if [ ! -d "$WORKSPACE" ]; then
    printf 'Workspace does not exist: %s\n' "$WORKSPACE" >&2
    return 1
  fi
  if [ ! -f "$WORKSPACE/$config" ]; then
    printf 'DANTE config does not exist: %s\n' "$WORKSPACE/$config" >&2
    return 1
  fi
  mkdir -p "$WORKSPACE/reports"
  docker run --rm -it \
    --name dante-local-run-spark1 \
    --publish 127.0.0.1:8889:8889 \
    --mount type=bind,source="$WORKSPACE",target=/workspace \
    --env-file "$WORKSPACE/.env" \
    --env-file "$WORKSPACE/.nemoclaw_env" \
    dante-local-run \
    execute --workspace /workspace --config "$config" "$@"
}

run_dante () {
  local config="$1"
  local workflow="$2"
  shift 2
  run_dante_exec "$config" --workflow "$workflow" "$@"
}

run_dante dante-ollama-nemoclaw.yaml deploy-nemoclaw-with-ollama
```

For Hermes, use the same container pattern with the matching provider/agent config and workflow, such as `--config dante-vllm-nemohermes.yaml --workflow deploy-nemohermes-with-vllm`. `deploy-nemohermes` has its own installer/model config and runs the NemoClaw installer with `NEMOCLAW_AGENT=hermes`, `NEMOCLAW_HERMES_DASHBOARD=1`, and `NEMOCLAW_HERMES_DASHBOARD_PORT=9119` before onboarding; the shared `validate-nemoclaw` task detects that Hermes path, checks the NemoHermes API on `hermes_api_port` 8642, checks the native dashboard on `hermes_dashboard_port` 9119, and publishes the Hermes dashboard proxy link instead of the OpenClaw dashboard link. Use the matching `destroy-nemohermes-with-*` workflow with the same provider/agent config for cleanup.

To resume the latest failed or interrupted OpenClaw/NemoClaw workflow after
fixing the issue, rerun the same provider config and workflow with `--resume`.
Dante selects the latest compatible incomplete `reports/<run-id>/` directory
and restores the successful boundary checkpoint before the recorded task:

```bash
run_dante dante-ollama-nemoclaw.yaml deploy-nemoclaw-with-ollama --resume
```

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

Use `--resume-report <run-id>` for exact selection and `--resume-from
<task>[#occurrence]` to rewind. The selected task runs again from its beginning,
so it must be idempotent.

Use the workspace-scoped `--name` for parallel runs across workspaces, for
example `dante-local-run-spark1`, `dante-local-run-spark2`, and
`dante-local-run-csp`. Do not add OpenClaw, Hermes, workflow, or custom
suffixes; there should be one active Dante container per workspace name.

## Workflow Selection

- Need quick all-provider smoke validation: `--config dante-demo-all-nemoclaw.yaml --workflow deploy-nemoclaw-all`; the demo profile and cache-preserving destroy defaults are already generated. Keep local Docker/BuildKit caches; no private registry is required.

- Need Ollama-backed NemoClaw: `deploy-nemoclaw-with-ollama`
- Need vLLM-backed NemoClaw: `deploy-nemoclaw-with-vllm`
- Need NIM-backed NemoClaw: `deploy-nemoclaw-with-nim`
- Need NVIDIA-hosted NemoClaw: `--config dante-nvidia-hosted-nemoclaw.yaml --workflow deploy-nvidia-hosted-nemoclaw`
- Need NVIDIA-hosted DeepCode: `--config dante-nvidia-hosted-nemoclaw.yaml --workflow deploy-nvidia-hosted-deepcode`
- Need one continuous OpenClaw validation across Ollama, vLLM, and NIM on the same VM: `--config dante-all-nemoclaw.yaml --workflow deploy-nemoclaw-all`
- Need one continuous Hermes validation across Ollama, vLLM, and NIM on the same VM: `--config dante-all-nemohermes.yaml --workflow deploy-nemohermes-all`
- Need cleanup after an interrupted all-provider OpenClaw run: `--config dante-all-nemoclaw.yaml --workflow destroy-nemoclaw-all`
- Need cleanup after an interrupted all-provider Hermes run: `--config dante-all-nemohermes.yaml --workflow destroy-nemohermes-all`
- Need NemoHermes instead of NemoClaw: use `deploy-nemohermes-with-ollama`, `deploy-nemohermes-with-vllm`, `deploy-nemohermes-with-nim`, or `--config dante-nvidia-hosted-nemohermes.yaml --workflow deploy-nvidia-hosted-hermes`
- Need performance metrics: choose an AIPerf profile first, then use the deploy workflows' built-in `aiperf` task for direct-provider plus agent-layer measurement.
- Need AWS EC2 lifecycle: use the generated CSP named workflows for standard provider paths because they include provision/deprovision and keep the SSM tunnel alive. Pass a custom task sequence explicitly only when deviating from those paths.
- Need private AWS EC2 lifecycle: enable SSM tfvars, keep `ssh_connection_method: "auto"` or `"aws-ssm"`, and keep provision plus follow-on tasks in one workflow so the process-scoped SSM tunnel remains alive.
- Need cleanup: use the matching `destroy-nemoclaw-with-*` or `destroy-nemohermes-with-*` workflow for the deploy path that was run

## Report Triage

Find the newest report directory and inspect structured JSON first:

```bash
latest="$(find "$WORKSPACE/reports" -mindepth 1 -maxdepth 1 -type d | sort | tail -n1)"
jq '.status, .tasks' "$latest/engine/report.json"
jq -r '.. | objects | select(.level? == "ERROR" or .level? == "WARN") | [.timestamp, .level, .message] | @tsv' "$latest/engine/log.json"
jq '.' "$latest/engine/stats.json"
```

If deploy succeeds but chat is blank, check `validate-nemoclaw` output and the runtime container logs. NIM and vLLM may return HTTP 400 for provider-specific chat-template or tool-call compatibility issues even when `/v1/models` and a simple smoke prompt pass.
