# NemoClaw Workspace And Workflow Reference

This reference is for local Claude or Codex agents that need to create a DANTE workspace, choose a NemoClaw workflow, run the `dante-local-run` container, and analyze the reports.

## Spark Workflow Ownership

Run all Spark lifecycle mutations through DANTE. The generated all-provider
workflow currently pulls each runtime image and downloads its model during that
provider's deployment, in Ollama, vLLM, then NIM order. It does not prefetch all
providers at workflow startup.

Do not supplement a run with manual `docker pull`, model-download containers,
background SSH prefetches, installation patches, or cleanup commands on Spark.
Such actions hide dependencies and timing from the workflow and prevent an
unattended user from reproducing the same result. Read-only SSH diagnostics and
log inspection remain available for troubleshooting. Implement any required
prefetching, repair or optimization in DANTE tasks and their `pkg` clients, with
generator configuration and normal task history, before executing it through
DANTE. Retain the configured caches across normal destroy/redeploy operations.

## Workspace Layout

Create one workspace directory per target:

```text
nemoclaw_workspace_<target>/
  dante.yaml
  dante-ollama-nemoclaw.yaml
  dante-vllm-nemoclaw.yaml
  dante-nim-nemoclaw.yaml
  dante-ollama-nemohermes.yaml
  dante-vllm-nemohermes.yaml
  dante-nim-nemohermes.yaml
  dante-all-nemoclaw.yaml
  dante-all-nemohermes.yaml
  dante-demo-ollama-nemoclaw.yaml
  dante-demo-vllm-nemoclaw.yaml
  dante-demo-nim-nemoclaw.yaml
  dante-demo-ollama-nemohermes.yaml
  dante-demo-vllm-nemohermes.yaml
  dante-demo-nim-nemohermes.yaml
  .env
  .nemoclaw_env
  README.md
  skills/nemoclaw/      # Optional exported local-agent skill collection
  terraform.tfstate      # AWS/CSP workspaces after provision
```

Do not copy these runtime artifacts when cloning one workspace into another:

```text
.dante/
reports/
failure-artifacts/
*.log
*.tmp
```

For an AWS/CSP workspace, `terraform.tfstate`, `terraform.tfstate.backup`, and generated `.dante/ssh` keys are operational state for the same VM lifecycle. Preserve them when continuing or deprovisioning the same VM, but do not copy them into a new target workspace unless the intent is to manage the same EC2 instance.

## Unattended OpenClaw CLI authorization

Generated workspaces declare this deployment authorization:

```yaml
tasks:
  deploy-nemoclaw:
    openclaw_cli_admin_policy: "managed-local-cli"
    openclaw_restart_approval_timeout_seconds: 300
```

Running this configuration authorizes DANTE to grant `operator.admin` to the
verified primary CLI inside the managed sandbox when a native gateway restart
requires it. DANTE checks the device ID and public key against the sandbox's
local identity, requires the expected operator CLI role and scope, and approves
the exact native request ID. It records approval metadata without credentials.
Browser and unrelated-device requests remain outside this policy. Destroy removes
the identity and grant; redeploy verifies a new identity under the same policy.

The task default for configurations that omit the setting remains `manual`.
Set `openclaw_cli_admin_policy: "manual"` for operator-reviewed deployments.
The timeout bounds the existing manual wait. Never enable a blanket device
approval loop or change upstream authentication to avoid a failed identity check.
This policy is OpenClaw-specific; it does not grant privileges to Hermes or DeepCode.

## Workspace Profiles

| Profile | Host source | SSH auth | Extra files | Workflows |
|---------|-------------|----------|-------------|-----------|
| DGX Spark | Fixed `ssh.ip_address`, such as `spark-1` | Username/password, with secrets in `.env` | No Terraform state | `deploy-nemoclaw-with-*`, `destroy-nemoclaw-with-*`, `deploy-nemohermes-with-*`, `destroy-nemohermes-with-*` |
| AWS EC2/CSP provisioned VM | Blank `ssh.ip_address`; DANTE fills host from `provision-nemoclaw-vm` result, including `127.0.0.1:<port>` when using provision-managed AWS SSM | `ubuntu` with generated `.dante/ssh` key unless `ssh.ssh_key_path` is set | Host-mounted `$HOME/.aws`, `terraform.tfstate`, generated `.dante/ssh` | `deploy-nemoclaw-with-*`, `destroy-nemoclaw-with-*`, `deploy-nemohermes-with-*`, `destroy-nemohermes-with-*`; generated CSP workflows include provision first and deprovision last |
| Existing AWS EC2 VM | Explicit `ssh.ip_address` or `DANTE_SSH_IPADDRESS` | `ubuntu` with `ssh.ssh_key_path` or a workspace key | No provisioning state required unless DANTE owns lifecycle | `deploy-nemoclaw-with-*`, `destroy-nemoclaw-with-*`, `deploy-nemohermes-with-*`, `destroy-nemohermes-with-*` |

Generate runtime workspaces outside `ci/workspaces` with `global.exec_mode: "standard"`. Use `dry-run` in validation copies. Keep `global.block_on_exit: "always"`, enable the Visualizer on `0.0.0.0`, and publish its YAML port on `127.0.0.1`. Do not override block-on-exit in Docker commands.

Keep provider-plus-agent configs in the same workspace. Use
`dante-ollama-nemoclaw.yaml`, `dante-vllm-nemoclaw.yaml`, and
`dante-nim-nemoclaw.yaml` for OpenClaw/NemoClaw runs. Use
`dante-ollama-nemohermes.yaml`, `dante-vllm-nemohermes.yaml`, and
`dante-nim-nemohermes.yaml` for NemoHermes runs. Select a config with Dante's
workspace-local `--config` flag on every run:

```bash
execute --workspace /workspace --config dante-vllm-nemoclaw.yaml --workflow deploy-nemoclaw-with-vllm
```

Use `dante.yaml` or `dante-all-nemoclaw.yaml` for the continuous OpenClaw
all-provider workflow and `dante-all-nemohermes.yaml` for the continuous Hermes
all-provider workflow. They rely on workflow-step `config:` overrides so
repeated agent deploy, `agent-eval`, and `aiperf` invocations can carry provider-specific
settings inside one Dante workflow. Spark all-provider workflows reuse the
existing VM, destroy the active runtime and agent state between provider passes,
and leave the VM intact. CSP all-provider workflows provision and connect to the
VM, destroy only the previous runtime before the next runtime provider, and
deprovision the VM at the end instead of uninstalling final agent state. The
same files also provide `destroy-nemoclaw-all` and `destroy-nemohermes-all` for
interrupted-run cleanup; Spark cleanup destroys runtime providers and agent
state while leaving the VM intact, and CSP cleanup archives available state
before deprovisioning the VM.

Use `dante-demo-<ollama|vllm|nim>-<nemoclaw|nemohermes>.yaml` for short
demo-profile runs that still exercise the selected runtime provider and agent
layer. The legacy `dante-demo-nemoclaw.yaml` and `dante-demo-nemohermes.yaml`
filenames remain Ollama aliases for compatibility.

DeepCode demo workflows live in the provider-specific NemoClaw demo configs.
For example, use `--config dante-demo-vllm-nemoclaw.yaml --workflow
deploy-nemo-deep-code-with-vllm` to run a short vLLM-backed DeepCode validation.

OpenClaw/NemoClaw workflows should rely on `deploy-nemoclaw` to start the
task-managed host-side OTEL collector by default and pass
`NEMOCLAW_OPENCLAW_OTEL*` into NemoClaw onboarding. `archive-nemoclaw-run` then
preserves the resulting `~/.dante/nemoclaw/otel` files under
`telemetry/openclaw-otel/`. NemoHermes workflows do not enable this
OpenClaw-specific collector path by default.

Keep the six configs structurally aligned inside each workspace. Shared task
blocks, ports, retry controls, archive behavior, credential-file names, and
lifecycle tasks should match. The expected differences are limited to the
selected provider/model/endpoint fields, the active `agent-eval` scenario, the
active direct and agent AIPerf targets, and the provider/agent-scoped workflow
names.

## Deterministic Workspace Generator

For the standard Spark and CSP workspaces, use the bundled generator instead of
hand-authoring the baseline files:

```bash
python3 src/dante/tasks/nemoclaw/skills/exercise-nemoclaw-workflows/scripts/generate_workspace.py \
  --profile spark1 \
  --aiperf-profile spark-balanced \
  --output "$HOME/nemoclaw_workspace_spark1" \
  --force
```

Choose the AIPerf profile before generation. Supported generator values are
`demo`, `smoke`, `spark-balanced`, `short-comparison`, `latency-shape`,
`throughput-sweep`, `long-context-output`, and `full-matrix`.

Supported profiles:

| Profile | Output convention | Notes |
| --- | --- | --- |
| `spark1` | `$HOME/nemoclaw_workspace_spark1` | Uses the first configured Spark host and non-conflicting local ports. |
| `spark2` | `$HOME/nemoclaw_workspace_spark2` | Uses the second configured Spark host and non-conflicting local ports. |
| `csp` | `$HOME/nemoclaw_workspace_csp` | Reproduces the checked-in CSP workspace shape, adds AWS/CSP provisioning, SSM, top-level AWS profile config, `credentials.sh`, and all-provider OpenClaw/Hermes workflows that provision/connect and deprovision the VM at the end. |

## Export Skill For Local Agents

When the workspace should be created by a local agent outside the Dante
container, first export the NemoClaw skill collection into the mounted
workspace. This keeps the first container run limited to copying agent
instructions and generator scripts, then the local agent can generate or update
the workspace before a second Dante container runs the workflow.

```bash
mkdir -p "$HOME/nemoclaw_workspace_csp"
docker run --rm \
  -v "$HOME/nemoclaw_workspace_csp:/out/workspace" \
  dante-local-run \
  skills export nemoclaw --workspace /out/workspace
```

The export creates:

```text
$HOME/nemoclaw_workspace_csp/skills/nemoclaw/exercise-nemoclaw-workflows/
```

After export, a local agent should read
`skills/nemoclaw/exercise-nemoclaw-workflows/SKILL.md` and run the exported
generator script from the workspace copy when reproducing a standard profile:

```bash
python3 "$HOME/nemoclaw_workspace_csp/skills/nemoclaw/exercise-nemoclaw-workflows/scripts/generate_workspace.py" \
  --profile csp \
  --aiperf-profile spark-balanced \
  --output "$HOME/nemoclaw_workspace_csp" \
  --force
```

The generator preserves `<workspace>/skills`, `.env`, `.nemoclaw_env`, `.dante`,
`.aws`, `reports`, `terraform.tfstate`, and `dante-actions.jsonl` when `--force`
is used, so exported skills, local secrets, and run state remain available
after the workspace files are regenerated. Fresh output contains placeholders
only, and generated YAML and README files must never contain values read from
those preserved credential files.

After generation, fill only local secret files. Do not copy `reports`, `.dante`,
Terraform state, or credentials from an unrelated workspace.

Generate runtime and validation workspaces outside `ci/workspaces`, such as under
`/tmp`. NemoClaw has no checked-in CI workspace. Refresh the public examples with
`scripts/generate_examples.py` after changing the generator.

## Provider YAML Readability

Generated workspace YAML files should be self-explanatory because
operators and later agents use them to execute DANTE across Spark and EC2
targets. Add the standard comment before every matching task config block under
`tasks:`.

Keep one blank line between top-level task config blocks. Define workflows as
comma-separated task-name rows, not repeated
`{name: ...}` entries. Do not create one-task workflow aliases; single tasks can
be executed directly with `--task <task-name>`. Each provider-specific YAML should contain only the
matching provider workflow group, with the matching deploy and destroy pair
adjacent. Keep generated named workflows limited to that provider's NemoClaw
deploy/destroy pair and NemoHermes deploy/destroy pair. CSP variants must include
`provision-nemoclaw-vm` first so blank host fields validate and the SSM tunnel
stays alive, and destroy variants should end with `deprovision-nemoclaw-vm`.
Run `archive-nemoclaw-run` before `deprovision-nemoclaw-vm` so the VM is still
available for remote artifact collection.
The archive bundle must include `manifest.json`, `timeline.json`, and
`bundle-check.json`; agents should inspect `bundle-check.json` before reporting
performance so missing artifacts, parse failures, or unredacted secret-shaped
values are surfaced separately from benchmark conclusions.
The all-provider files are the exception to the compact workflow style: their
deploy workflows use expanded `{name, config}` workflow entries because each
provider pass must override the agent deploy task, `agent-eval`, and `aiperf`
independently.
Spark OpenClaw deploy workflows should run `connect-nemoclaw-vm`, each provider
pass, runtime destroy task, and agent destroy task; Spark Hermes deploy
workflows use the same high-level shape. CSP OpenClaw deploy workflows should
run `provision-nemoclaw-vm`, `connect-nemoclaw-vm`, each provider pass, runtime
destroy tasks only between provider transitions, and `deprovision-nemoclaw-vm`
at the end; CSP Hermes deploy workflows use the same high-level shape. Each
all-provider file should also define an interrupted-run cleanup workflow,
`destroy-nemoclaw-all` or `destroy-nemohermes-all`; Spark cleanup should run all
runtime destroy tasks, the matching agent destroy task, and
`archive-nemoclaw-run`, while CSP cleanup should run `provision-nemoclaw-vm`,
`archive-nemoclaw-run`, and `deprovision-nemoclaw-vm`.
Pass custom task sequences explicitly through the container command instead of
adding aliases, for example
`execute --workspace /workspace --config dante-ollama-nemoclaw.yaml provision-nemoclaw-vm
deploy-ollama connect-nemoclaw-vm deploy-nemoclaw
validate-nemoclaw agent-eval aiperf archive-nemoclaw-run`.
Do not change config values just to add comments.

| Task | Standard comment |
| --- | --- |
| `provision-nemoclaw-vm` | `# Provisions the AWS VM, networking, SSH/SSM access, and connection details for NemoClaw.` |
| `deprovision-nemoclaw-vm` | `# Destroys the AWS VM and infrastructure created by provision-nemoclaw-vm.` |
| `connect-nemoclaw-vm` | `# Opens local SSH/SSM forwards to the NemoClaw host for dashboards and runtime APIs.` |
| `deploy-nemoclaw` | `# Installs and onboards NemoClaw/OpenClaw using the configured inference provider and model.` |
| `deploy-nemohermes` | `# Installs and onboards NemoHermes by running the NemoClaw installer with the Hermes agent.` |
| `validate-nemoclaw` | `# Checks the selected NemoClaw agent runtime, sandbox health, dashboard access, and configured credentials.` |
| `destroy-nemoclaw` | `# Uninstalls NemoClaw/OpenClaw and removes the configured sandbox and related artifacts.` |
| `destroy-nemohermes` | `# Cleans up NemoHermes by reusing the NemoClaw destroy flow.` |
| `deploy-ollama` | `# Starts the Ollama runtime container and preloads the configured models.` |
| `destroy-ollama` | `# Stops and removes the Ollama container and optionally its model volume.` |
| `deploy-vllm` | `# Starts the vLLM OpenAI-compatible runtime container with the configured model args.` |
| `destroy-vllm` | `# Stops and removes the vLLM container and optionally its model cache volume.` |
| `deploy-nim` | `# Starts the NIM OpenAI-compatible runtime container with the configured image and model.` |
| `destroy-nim` | `# Stops and removes the NIM container and optionally its model cache volume.` |
| `agent-eval` | `# Runs deterministic agent task-efficacy scenarios and publishes quality metrics.` |
| `validate-nemo-deep-code` | `# Validates NemoClaw Deep Code prompts through dcode inside the OpenShell sandbox and records perf metrics.` |
| `aiperf` | `# Runs AIPerf through the selected agent API and direct runtime API, then publishes metrics.` |
| `archive-nemoclaw-run` | `# Archives the current NemoClaw run bundle for later analysis and completeness checks.` |

Example task block formatting:

```yaml
tasks:
  # Starts the Ollama runtime container and preloads the configured models.
  deploy-ollama:
    hostname: "spark-1"
    port: 11434

  # Runs AIPerf through the selected agent API and direct runtime API, then publishes metrics.
  aiperf:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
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
        tokenizer: "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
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
        tokenizer: "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
    ui: "none"
    extra_args:
      - "--no-server-metrics"
    streaming: true

  # Archives the current NemoClaw run bundle for later analysis and completeness checks.
  archive-nemoclaw-run:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
    run_when: always
```

Deep Code workflows are not the same as standard OpenClaw API benchmark
workflows. To exercise NemoClaw's `langchain-deepagents-code` agent in a
generated workspace, use the matching provider-specific NemoClaw config:
`dante-ollama-nemoclaw.yaml`, `dante-vllm-nemoclaw.yaml`, or
`dante-nim-nemoclaw.yaml`. Each config exposes its matching
`deploy-nemo-deep-code-with-<provider>` workflow. Override
`deploy-nemoclaw.agent_name`, `deploy-nemoclaw.openclaw_otel_enabled`, and
DeepCode-safe policy presets only on the Deep Code workflow step and include
`validate-nemo-deep-code` after `deploy-nemoclaw`. Do not include `validate-nemoclaw`,
`agent-eval`, or `aiperf` unless the Deep Code sandbox also exposes a
compatible API endpoint for those tasks. Each provider config also exposes
`destroy-nemo-deep-code-with-<provider>` as a cleanup alias over the matching
provider runtime and `destroy-nemoclaw` tasks.

```yaml
tasks:
  # Installs and onboards NemoClaw/OpenClaw using the configured inference provider and model.
  deploy-nemoclaw:
    sandbox_name: "nemoclaw"

  # Validates NemoClaw Deep Code prompts through dcode inside the OpenShell sandbox and records perf metrics.
  validate-nemo-deep-code:
    sandbox_name: "nemoclaw"
    repetitions: 1
    parallel_workers: 1
    prompts:
      - name: "repo-summary"
        prompt: "Summarize this repository in five bullets."

workflows:
  deploy-nemo-deep-code-with-ollama:
    - name: deploy-ollama
    - name: connect-nemoclaw-vm
    - name: deploy-nemoclaw
      config:
        agent_name: "langchain-deepagents-code"
        openclaw_otel_enabled: false
        policy_presets: "local-inference,npm,pypi,brew,github,huggingface,brave,jira,outlook"
    - name: validate-nemo-deep-code
    - name: archive-nemoclaw-run
  destroy-nemo-deep-code-with-ollama: destroy-ollama, destroy-nemoclaw, archive-nemoclaw-run
```

Example workflow formatting:

```yaml
workflows:
  # Ollama NemoClaw workflows
  deploy-nemoclaw-with-ollama: deploy-ollama, connect-nemoclaw-vm, deploy-nemoclaw, validate-nemoclaw, agent-eval, aiperf, archive-nemoclaw-run
  destroy-nemoclaw-with-ollama: destroy-ollama, destroy-nemoclaw, archive-nemoclaw-run
```

NemoHermes uses a separate provider/agent config:

```yaml
workflows:
  # Ollama NemoHermes workflows
  deploy-nemohermes-with-ollama:
    - name: deploy-ollama
    - name: connect-nemoclaw-vm
    - name: deploy-nemohermes
    - name: validate-nemoclaw
    - name: agent-eval
    - name: aiperf
    - name: archive-nemoclaw-run
  destroy-nemohermes-with-ollama: destroy-ollama, destroy-nemohermes, archive-nemoclaw-run
```

For CSP generated workspaces, the same workflow names include provisioning:

```yaml
workflows:
  # Ollama NemoHermes workflows
  deploy-nemohermes-with-ollama:
    - name: provision-nemoclaw-vm
    - name: deploy-ollama
    - name: connect-nemoclaw-vm
    - name: deploy-nemohermes
    - name: validate-nemoclaw
    - name: aiperf
    - name: archive-nemoclaw-run
  destroy-nemohermes-with-ollama: provision-nemoclaw-vm, destroy-ollama, destroy-nemohermes, archive-nemoclaw-run, deprovision-nemoclaw-vm
```

## Env Files

Use `.env` for DANTE task environment and host-side credentials:

```dotenv
SSH_USER=
SSH_PASSWORD=
NEMOCLAW_SUDO_PASSWORD=
NVIDIA_API_KEY=
NGC_API_KEY=
HF_TOKEN=
HUGGING_FACE_HUB_TOKEN=
```

For AWS/CSP provisioning, configure the non-secret AWS selector in `dante.yaml` and mount the host AWS config directory into the Dante container:

```yaml
aws:
  region: "us-west-2"
  profile: "default"
  sdk_load_config: true
  shared_config_file: "/root/.aws/config"
```

The host file `$HOME/.aws/config` must contain the selected profile. Mount the whole `$HOME/.aws` directory, not just the config file, so SSO and CLI cache files under `.aws/sso/cache` and `.aws/cli/cache` are available inside the Dante container. That profile can use static credentials, SSO, or `credential_process`, but do not generate or mount a workspace-local AWS env file for new CSP workspaces.

Cloud provider credentials should scale through the same mounted-config-store
pattern. DANTE provider YAML should select identities, projects, subscriptions,
and regions; credential material should stay in the provider's normal host-side
config store or CI-generated config file.

| Provider | Container mount | YAML selectors | Provider env or args |
| --- | --- | --- | --- |
| AWS | `$HOME/.aws` to `/root/.aws` | `aws.profile`, `aws.region`, `aws.shared_config_file` | `AWS_PROFILE`, `AWS_REGION`, `AWS_CONFIG_FILE`, `--profile`, `--region` |
| GCP | `$HOME/.config/gcloud` to `/root/.config/gcloud` | `gcp.project`, `gcp.account`, `gcp.config_dir` or `gcp.application_credentials_file` | `CLOUDSDK_CONFIG`, `GOOGLE_APPLICATION_CREDENTIALS`, `GOOGLE_CLOUD_PROJECT`, `--project` |
| Azure | `$HOME/.azure` to `/root/.azure` | `azure.subscription_id`, `azure.tenant_id`, `azure.config_dir` | `AZURE_CONFIG_DIR`, `ARM_SUBSCRIPTION_ID`, `ARM_TENANT_ID`, `--subscription` |

AWS is implemented for NemoClaw provisioning today. GCP and Azure entries
describe the expected client/task shape for future provisioning support; do not
claim those providers are supported by `provision-nemoclaw-vm` until the
corresponding clients and modules exist.

Use `.nemoclaw_env` only for credentials that should be written into NemoClaw and OpenClaw credential stores:

```dotenv
NVIDIA_API_KEY=
GITHUB_TOKEN=
```

An empty `.nemoclaw_env` is acceptable for Docker `--env-file`. Do not set `tasks.deploy-nemoclaw.nemoclaw_credentials_file: ".nemoclaw_env"` unless the file contains at least one real non-empty `KEY=VALUE` pair.

## SSH Access Modes

Every NemoClaw task that acts on a host does so over SSH. Document the access mode in the workspace `README.md` so a local Claude or Codex agent knows how to run direct diagnostics without guessing.

Use `connect-nemoclaw-vm` when OpenClaw or model endpoints should stay private on the target host. Prefer compact `host:port` endpoint strings for forwards:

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
```

The remote ports stay at the provider defaults that NemoClaw expects. Change only the local ports when multiple workspaces run from the same operator machine.

For DGX Spark targets such as `spark-1` or `spark-2`, use username/password auth:

```yaml
ssh:
  ip_address: "spark-1"
  user: "spark-user"
  password: ""
  ssh_key_path: ""
```

Put the password in `.env`, not in provider YAML:

```dotenv
SSH_PASSWORD=<spark-login-password>
NEMOCLAW_SUDO_PASSWORD=<spark-sudo-password>
```

Manual diagnostics should use an interactive SSH login and let the terminal prompt for the password:

```bash
ssh spark-user@spark-1
```

For provisioned EC2 NemoClaw VMs, prefer key auth. The default AWS module uses the `ubuntu` user. If `tasks.provision-nemoclaw-vm.public_key` is empty, DANTE generates a workspace-local keypair under `$WORKSPACE/.dante/ssh` and later deploy, validate, AIPerf, destroy, and deprovision tasks automatically try that key before password auth.

For workflows that include `provision-nemoclaw-vm`, leave `ssh.ip_address`, task-level `hostname`, and task-level `user` blank unless you intentionally want to override the provision result. DANTE fills the host from the provision task result. When `ssh_connection_method` is `auto` and the VM publishes an SSM target, provision starts an AWS SSM local port forward to remote SSH port `22`, verifies SSH through that loopback endpoint, and publishes `hostname` as `127.0.0.1:<local-port>` for later tasks in the same Dante process. Use `ssh_connection_method: "direct"` only when public or private TCP SSH is reachable without SSM.

Manual diagnostics against a DANTE-provisioned EC2 VM should use the command emitted in the `provision-nemoclaw-vm` logs. The shape is:

```bash
ssh -i "$WORKSPACE/.dante/ssh/nemoclaw-spark_id_ed25519" ubuntu@<ec2-reachable-ip-or-dns>
ssh -i "$WORKSPACE/.dante/ssh/nemoclaw-spark_id_ed25519" -p <ssm-local-port> ubuntu@127.0.0.1
```

When debugging from inside the running DANTE container, exec into the container and use the workspace mount path:

```bash
docker exec -it <dante-container-name-or-id> /bin/bash

ssh -i /workspace/.dante/ssh/nemoclaw-spark_id_ed25519 \
  -p <ssm-local-port> \
  -o IdentitiesOnly=yes \
  -o StrictHostKeyChecking=accept-new \
  ubuntu@127.0.0.1
```

If that returns `connect: connection refused`, the process-scoped SSM tunnel is not running in that container. Start it in another shell in the same DANTE container, using the `instance_id`, `region`, and `ssh_port` from the latest `provision-nemoclaw-vm` report:

```bash
aws ssm start-session \
  --region <aws-region> \
  --target <instance-id> \
  --document-name AWS-StartPortForwardingSession \
  --parameters '{"portNumber":["22"],"localPortNumber":["<ssm-local-port>"]}'
```

The provision-managed AWS SSM port forward is process-scoped. Keep provision plus deploy, validate, AIPerf, destroy, or deprovision in one workflow when later tasks should reuse that tunnel. For a separate Docker run against the same private VM, either re-run a provision workflow to recreate the idempotent SSM tunnel from state, or start an operator-managed TCP tunnel and point `ssh.ip_address`/`DANTE_SSH_IPADDRESS` at it.

If the EC2 VM has no public IP and SSM is not enabled, `provision-nemoclaw-vm` records `private_ip`, `instance_id`, and `ssm_target`, then skips direct public SSH readiness. DANTE still needs a reachable TCP SSH path from the machine or container running DANTE before deploy, validate, AIPerf, or destroy tasks can run. Use one of these patterns and document it in the workspace `README.md`:

- VPN, Tailscale, or WireGuard address: set `ssh.ip_address` or `DANTE_SSH_IPADDRESS` to the private reachable name/IP.
- Bastion, EC2 Instance Connect Endpoint, or an operator-managed SSM Session Manager tunnel: start the TCP tunnel first, then point `ssh.ip_address` at the reachable endpoint. Manual diagnostics can use `~/.ssh/config` aliases, but DANTE's current internal SSH client does not execute OpenSSH `ProxyJump` or `ProxyCommand` entries itself.

For private AWS test workspaces, use task fields and Terraform variables like these and keep provision plus follow-on tasks in one workflow:

```yaml
tasks:
  provision-nemoclaw-vm:
    ssh_connection_method: "auto"
    ssm_local_host: "127.0.0.1"
    ssm_local_port: 0
    ssm_remote_port: 22
    ssm_tunnel_timeout_seconds: 300
    tfvars:
      - key: "associate_public_ip_address"
        value: "false"
      - key: "enable_ssm"
        value: "true"
      - key: "create_ssm_vpc_endpoints"
        value: "true"
      - key: "create_nat_gateway"
        value: "true"
```

The Dante runtime image includes `openssh-client`, the AWS CLI, and `session-manager-plugin` for this path. AWS credentials must allow `ssm:StartSession` against the target instance, and the EC2 instance profile must let the managed instance register with Systems Manager. Private SSM VPC endpoints require VPC DNS support and DNS hostnames; if an older shared VPC lacks those attributes, use NAT egress or update the VPC before enabling private SSM endpoints.

For an existing EC2 VM with an operator-managed key, set `ssh.ssh_key_path` and leave `ssh.password` blank:

```yaml
ssh:
  ip_address: "<ec2-reachable-ip-or-dns>"
  user: "ubuntu"
  password: ""
  ssh_key_path: "~/.ssh/<private-key>"
```

Do not copy generated keys between unrelated workspaces. If a workspace is cloned for a different EC2 VM, let `provision-nemoclaw-vm` generate a new `.dante/ssh` keypair or configure the intended `ssh.ssh_key_path`.

## Baseline Provider YAML

This template exercises the full NemoClaw task family. For DGX Spark or an existing EC2 VM, replace placeholder host and user values. For a provisioned CSP workspace, keep `ssh.ip_address` and task-level `hostname` fields blank and use `ssh.user: "ubuntu"` so DANTE can consume the `provision-nemoclaw-vm` result. A CSP validation copy uses `global.exec_mode: "dry-run"`, `global.block_on_exit: "always"`, `tofu.iac_directory: "/iac"`, and `tofu.output_dir: "iac"`; host-local CSP workspaces generated under `$HOME` use `global.exec_mode: "standard"`. Materialize this as one of the six `dante-<provider>-<agent>.yaml` files and keep only the workflow pair plus the direct provider and agent AIPerf targets for that provider/agent combination.

The baseline task blocks include the standard comments. When materializing the
workflow list into a real workspace, keep workflows as compact comma-separated
task-name rows, as shown in the readability example above.

```yaml
global:
  environment: "noop"
  exec_mode: "standard"
  block_on_exit: "always"
  visualizer:
    enabled: true
    host: "127.0.0.1"
    port: 8888
    theme: "light"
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
  streamer:
    enabled: true
    host: "127.0.0.1"
    port: 8080
    show_controls: true

tofu:
  binary_path: "terraform"
  iac_directory: "/iac"
  output_dir: "iac"
  state_file: "terraform.tfstate"

aws:
  region: "us-west-2"
  profile: "default"
  sdk_load_config: true
  shared_config_file: "/root/.aws/config"

ssh:
  ip_address: "<target-host>"
  user: "<ssh-user>"
  password: ""
  ssh_key_path: ""

tasks:
  # Provisions the AWS VM, networking, SSH/SSM access, and connection details for NemoClaw.
  provision-nemoclaw-vm:
    provider: "aws"
    name: "nemoclaw-spark"
    instance_type: "g5.4xlarge"
    tfvars_file: ""
    allowed_cidrs: []
    ssh_readiness_timeout_seconds: 600
    ssh_connection_method: "auto"
    ssm_local_host: "127.0.0.1"
    ssm_local_port: 0
    ssm_remote_port: 22
    ssm_tunnel_timeout_seconds: 300
    tags:
      - key: "purpose"
        value: "nemoclaw"

  # Opens local SSH/SSM forwards to the NemoClaw host for dashboards and runtime APIs.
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

  # Installs and onboards NemoClaw/OpenClaw using the configured inference provider and model.
  deploy-nemoclaw:
    repo_url: "https://github.com/NVIDIA/NemoClaw.git"
    nemoclaw_repo_ref: "latest"
    install_dir: "/tmp/nemoclaw"
    state_dir: "~/.dante/nemoclaw"
    sandbox_name: "nemoclaw"
    sandbox_gpu: false
    install_timeout_seconds: 3600
    onboard_session_mode: "auto"
    public_dashboard_forward: false

    # Leave blank unless .nemoclaw_env contains real non-empty KEY=VALUE credentials.
    nemoclaw_credentials_file: ""

    # Set provider, model, and endpoint explicitly for the model OpenClaw should
    # use. Do not rely on a runtime deploy task to fill these model settings.
    inference_provider: "ollama"
    inference_model: "nemotron-3.5-lightning:30b"
    inference_endpoint_url: "http://host.openshell.internal:11434"
    openclaw_provider_timeout_seconds: 300
    # Local runtimes publish on 0.0.0.0 so OpenClaw inside the OpenShell
    # sandbox can reach them through host.openshell.internal. Loopback-bound
    # vLLM and NIM configs can still use the Dante VM-local proxy fallback.
    inference_proxy_enabled: true

    # Explicit Ollama switch:
    # inference_provider: "ollama"
    # inference_model: "nemotron-3.5-lightning:30b"
    # inference_endpoint_url: "http://host.openshell.internal:11434"

    # Explicit NIM switch:
    # inference_provider: "nim"
    # inference_model: "nvidia/nemotron-3.5-lightning-30b-a3b"
    # inference_endpoint_url: "http://host.openshell.internal:8000/v1"

    # Explicit vLLM switch:
    # inference_provider: "vllm"
    # inference_model: "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
    # inference_endpoint_url: "http://host.openshell.internal:8000/v1"

    # Explicit OpenAI-compatible endpoint switch:
    # inference_provider: "custom"
    # inference_model: "<served-model-id>"
    # inference_endpoint_url: "http://<host>:8000/v1"

  # Installs and onboards NemoHermes by running the NemoClaw installer with the Hermes agent.
  deploy-nemohermes:
    nemoclaw_credentials_file: ".nemoclaw_env"
    nemoclaw_repo_ref: "latest"
    install_dir: "/tmp/nemoclaw"
    state_dir: "~/.dante/nemoclaw"
    sandbox_name: "nemoclaw"
    deployment_name: "nemohermes"
    config_path: ""
    deploy_command: ""
    sandbox_gpu: false
    inference_provider: "ollama"
    inference_model: "nemotron-3.5-lightning:30b"
    inference_endpoint_url: "http://host.openshell.internal:11434"
    install_timeout_seconds: 3600
    onboard_session_mode: "auto"
    hermes_dashboard_enabled: true
    hermes_dashboard_port: 9119
    hermes_dashboard_tui: false
    public_dashboard_forward: false

  # Checks the selected NemoClaw agent runtime, sandbox health, dashboard access, and configured credentials.
  validate-nemoclaw:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
    state_dir: "~/.dante/nemoclaw"
    sandbox_name: "nemoclaw"
    agent_name: "auto"
    dashboard_port: 18789
    hermes_api_port: 8642
    hermes_dashboard_port: 9119
    validation_timeout_seconds: 300
    public_dashboard_forward: false
    keep_dashboard_forward: true
    nemoclaw_credentials_file: ""

  # Starts the Ollama runtime container and preloads the configured models.
  deploy-ollama:
    image: "ollama/ollama:latest"
    container_name: "ollama"
    volume_name: "ollama"
    listen_host: "0.0.0.0"
    port: 11434
    preload_models:
      - "nemotron-3.5-lightning:30b"
    use_gpus: true
    pull_image: true
    smoke_test_inference: false

  # Starts the vLLM OpenAI-compatible runtime container with the configured model args.
  deploy-vllm:
    image: "vllm/vllm-openai:v0.27.1"
    container_name: "vllm"
    cache_volume_name: "vllm-huggingface"
    listen_host: "0.0.0.0"
    port: 8000
    startup_timeout_seconds: 1200
    use_gpus: true
    use_host_ipc: true
    pull_image: true
    smoke_test_inference: true
    vllm_args:
      model: "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
      served_model_name: "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
      tensor_parallel_size: 1
      trust_remote_code: true
      gpu_memory_utilization: 0.80
      max_model_len: 8192
      max_num_seqs: 8
      max_num_batched_tokens: 4096
      enable_chunked_prefill: true
      enable_prefix_caching: true

  # Starts the NIM OpenAI-compatible runtime container with the configured image and model.
  deploy-nim:
    max_retries: 2
    min_successes: 1
    retry_duration: 30s
    # Pin an exact tag from the NGC catalog for the selected model/platform.
    # Latest known-good tag for this generated DGX Spark profile: 1.0.0-variant.
    image: "nvcr.io/nim/nvidia/nemotron-3.5-lightning-30b-a3b:2.0.13"
    model_name: "nvidia/nemotron-3.5-lightning-30b-a3b"
    nim_served_model_name: "nvidia/nemotron-3.5-lightning-30b-a3b"
    container_name: "nim"
    cache_volume_name: "nim-cache"
    listen_host: "0.0.0.0"
    port: 8000
    startup_timeout_seconds: 3600
    use_gpus: true
    use_host_ipc: false
    shm_size: "16g"
    pull_image: true
    smoke_test_inference: true
    nim_args: {}

  # Runs AIPerf through the selected agent API and direct runtime API, then publishes metrics.
  aiperf:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
    state_dir: "~/.dante/nemoclaw"
    artifact_dir: "~/.dante/nemoclaw/aiperf/artifacts"
    runner: "docker"
    # Pin the linux/amd64 manifest digest for AIPerf 0.8.0 on x86_64 hosts.
    # Pulling the multi-platform tag can fail on nvcr.io with
    # "Incorrect Repository Format" after all layers download.
    container_image: "nvcr.io/nvidia/ai-dynamo/aiperf@sha256:ddb78491f2dce4bba56da5fc2dacf07fcf0ccafa6d988746effb6c9d9cd9c187"
    pull_container_image: true
    container_use_gpus: true
    # Keep AIPerf independent and explicit. Standard generated workspaces
    # benchmark both the active OpenClaw/Hermes agent API and the selected
    # direct provider API so agent-only failures are visible in one run.
    skip_unreachable_targets: true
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
    # Default Spark balanced profile. Use smoke only for endpoint wiring and
    # throughput-sweep only when a deeper load-scaling run is acceptable.
    concurrency: [1, 2, 5]
    input_tokens: [200]
    output_tokens: [128]
    request_count: 20
    warmup_requests: 1
    timeout_seconds: 1800
    endpoint_timeout_seconds: 900
    endpoint_type: "chat"
    tokenizer: ""
    tokenizers:
      "nemotron-3.5-lightning:30b": "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
      "openclaw": "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
      "openclaw/default": "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
      "hermes": "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"
    ui: "none"
    streaming: true
    fail_on_benchmark_error: false

  # Archives the current NemoClaw run bundle for later analysis and completeness checks.
  archive-nemoclaw-run:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
    run_when: always

  # Uninstalls NemoClaw/OpenClaw and removes the configured sandbox and related artifacts.
  destroy-nemoclaw:
    install_dir: "/tmp/nemoclaw"
    state_dir: "~/.dante/nemoclaw"
    sandbox_name: "nemoclaw"
    remove_install_dir: true
    remove_related_docker_artifacts: true
    remove_docker_group_membership: false

  # Cleans up NemoHermes by reusing the NemoClaw destroy flow.
  destroy-nemohermes:
    state_dir: "~/.dante/nemoclaw"
    sandbox_name: "nemoclaw"
    deployment_name: "nemohermes"
    destroy_command: ""

  # Stops and removes the Ollama container and optionally its model volume.
  destroy-ollama:
    container_name: "ollama"
    volume_name: "ollama"
    remove_volume: false

  # Stops and removes the vLLM container and optionally its model cache volume.
  destroy-vllm:
    container_name: "vllm"
    cache_volume_name: "vllm-huggingface"
    remove_cache_volume: false

  # Stops and removes the NIM container and optionally its model cache volume.
  destroy-nim:
    container_name: "nim"
    cache_volume_name: "nim-cache"
    remove_cache_volume: false

  # Destroys the AWS VM and infrastructure created by provision-nemoclaw-vm.
  deprovision-nemoclaw-vm:
    provider: "aws"
    name: "nemoclaw-spark"
    instance_type: "g5.4xlarge"
    tfvars_file: ""

workflows:
  # Ollama NemoClaw workflows
  deploy-nemoclaw-with-ollama: deploy-ollama, connect-nemoclaw-vm, deploy-nemoclaw, validate-nemoclaw, agent-eval, aiperf, archive-nemoclaw-run
  destroy-nemoclaw-with-ollama: destroy-ollama, destroy-nemoclaw, archive-nemoclaw-run
```

## Model Configuration Independence

Keep model configuration explicit in every task that consumes it. Runtime deploy
tasks, NemoClaw onboarding, and AIPerf have different consumers and retry
behavior, so do not depend on a prior task result to copy model settings into a
later task. Set AIPerf endpoint fields explicitly as well, because task-level
retry does not preserve the runtime deploy result that previously supplied them.

The current exception is local vLLM/NIM onboarding through Dante's
sandbox-facing proxy: leaving `deploy-nemoclaw.inference_endpoint_url` empty
intentionally consumes the `deploy-vllm` or `deploy-nim` result to build that
proxy. Even in that mode, keep `deploy-nemoclaw.inference_model` explicit.

When switching models or providers, update the applicable fields together:

- `deploy-ollama.preload_models` for the Ollama model tags to pull.
- `deploy-vllm.vllm_args.model` for the vLLM served model.
- `deploy-nim.image` and `deploy-nim.model_name` for the NIM image and served model ID.
- `deploy-nemoclaw.inference_provider`, `inference_model`, and usually `inference_endpoint_url` for OpenClaw onboarding.
- `aiperf.targets`, `skip_unreachable_targets`, agent headers, target `provider` labels, target `tokenizer` values, and `tokenizers` for benchmark targeting.

## Provider Configuration Matrix

Use this matrix when recreating a workspace. Pick one provider path, then fill
all listed task fields before running the workflow.

| Provider | Runtime deploy task config | `deploy-nemoclaw` config | `aiperf` config |
| --- | --- | --- | --- |
| Ollama | `deploy-ollama.preload_models: ["nemotron-3.5-lightning:30b"]`, `listen_host: "127.0.0.1"`, `port: 11434` | `inference_provider: "ollama"`, `inference_model: "nemotron-3.5-lightning:30b"`, `inference_endpoint_url: "http://127.0.0.1:11434"`, `ollama_require_tools: false`, `openclaw_provider_timeout_seconds: 300` | Direct target `ollama-direct` at `http://127.0.0.1:11434/v1`, model `nemotron-3.5-lightning:30b`, tokenizer `nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4`; agent target OpenClaw at `http://127.0.0.1:18789/v1` with auth headers and model `openclaw/default`, or Hermes at `http://127.0.0.1:8642/v1` with `Authorization: Bearer ${HERMES_API_SERVER_KEY}` and model `nemotron-3.5-lightning:30b`; `skip_unreachable_targets: true` |
| vLLM | `deploy-vllm.image: "vllm/vllm-openai:v0.27.1"`, `deploy-vllm.vllm_args.model: "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"`, `max_model_len: 65536`, `max_num_seqs: 8`, `max_num_batched_tokens: 4096`, `enable_chunked_prefill: true`, `enable_prefix_caching: true`, `moe_backend: "marlin"`, `kv_cache_dtype: "fp8"`, `mamba_backend: "flashinfer"`, `mamba_cache_mode: "align"`, `reasoning_parser: "nemotron_v3"`, `enable_auto_tool_choice: true`, `tool_call_parser: "qwen3_coder"`, `gpu_memory_utilization: 0.80`, `trust_remote_code: true` | `inference_provider: "vllm"`, `inference_model: "nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4"`, `inference_endpoint_url: "http://host.openshell.internal:8000/v1"` | Direct target `vllm-direct` at `http://127.0.0.1:8000/v1`, model/tokenizer `nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4`; same OpenClaw or Hermes agent target wired with provider `vllm` |
| NIM | `deploy-nim.image: "nvcr.io/nim/nvidia/nemotron-3.5-lightning-30b-a3b:2.0.13"`, `deploy-nim.model_name: "nvidia/nemotron-3.5-lightning-30b-a3b"`, `deploy-nim.nim_served_model_name: "nvidia/nemotron-3.5-lightning-30b-a3b"`, `listen_host: "0.0.0.0"`, `port: 8000`, `nim_args: {}` | `inference_provider: "nim"`, `inference_model: "nvidia/nemotron-3.5-lightning-30b-a3b"`, `inference_endpoint_url: "http://host.openshell.internal:8000/v1"` | Direct target `nim-direct` at `http://127.0.0.1:8000/v1`, model `nvidia/nemotron-3.5-lightning-30b-a3b`, tokenizer `nvidia/NVIDIA-Nemotron-3.5-Lightning-30B-A3B-NVFP4`; same OpenClaw or Hermes agent target wired with provider `nim` |
| NVIDIA-hosted | None | `inference_provider: "nvidia"`, `inference_model: "nvidia/nemotron-3-ultra-550b-a55b"`, empty `inference_endpoint_url`; requires `NVIDIA_API_KEY` | Direct target `nvidia-hosted-direct` at `https://integrate.api.nvidia.com/v1` with `Authorization: Bearer ${NVIDIA_API_KEY}`, model `nvidia/nemotron-3-ultra-550b-a55b`, tokenizer `nvidia/NVIDIA-Nemotron-3-Ultra-550B-A55B-NVFP4`, and `require_models_available: false`; same OpenClaw or Hermes agent target wired with provider label `nvidia-hosted` |

Generated NVIDIA-hosted workflow names must identify both the hosted provider
and the selected path: `deploy-nvidia-hosted-nemoclaw`,
`deploy-nvidia-hosted-hermes`, or `deploy-nvidia-hosted-deepcode`, with
matching `destroy-nvidia-hosted-*` workflows.

Notes:

- `deploy-nemoclaw.inference_endpoint_url` and AIPerf target URLs are not the same URL. NemoClaw/OpenClaw may need a sandbox-reachable provider URL such as `host.openshell.internal`; AIPerf runs on the target host and should use VM-local loopback for both the direct provider API and the OpenClaw or Hermes OpenAI-compatible API.
- Hosted providers are the exception: their direct AIPerf target URL is the hosted HTTPS API base URL, because there is no VM-local runtime endpoint.
- Generated direct Ollama AIPerf targets use the Nemotron Nano tokenizer mapping explicitly. Add provider-specific fixed-output controls only when the selected runtime supports them and the operator wants strict output-token comparability.
- Qwen NIM compatibility targets must not use `reasoning_effort:none`; NIM rejects that value. They use `request_body_overrides.chat_template_kwargs.enable_thinking: false` so direct NIM and OpenClaw/Hermes-over-NIM requests return assistant `content` instead of reasoning-only output.
- For OpenClaw/NemoClaw runs, `deploy-nemoclaw` enables `gateway.http.endpoints.chatCompletions.enabled` in OpenClaw and restarts the gateway when needed. This is what makes `http://127.0.0.1:18789/v1/models` and `/v1/chat/completions` usable for validation, agent-eval, and AIPerf.
- Standard generated workspaces set explicit `host.openshell.internal` provider endpoints so retrying only `deploy-nemoclaw` does not require an in-memory provider task result. The VM-local proxy path is still available for older loopback-bound vLLM/NIM configs.
- Retrying only `aiperf` must work from its own `aiperf` block, so always set direct provider and agent `targets` explicitly. Use direct-only `runtime`, `openai_base_url`, and `models` only when the operator explicitly asks to bypass OpenClaw/Hermes entirely.
- Direct provider success does not prove OpenClaw/Hermes success. Agent targets can still fail because of auth/header injection, gateway routing, sandbox egress policy, model aliasing, streaming translation, response-shape normalization, tool metadata handling, or agent timeout behavior.

## Runtime Notes

For NIM:

- `deploy-nim` has no built-in image or model default. Every workspace must explicitly set both `tasks.deploy-nim.image` and `tasks.deploy-nim.model_name`; generated workspaces get these values from the selected generator profile.
- Put `NGC_API_KEY` or `NVIDIA_API_KEY` in `.env` if the host must log in to `nvcr.io`.
- Resolve the NIM image tag before writing `dante-nim-nemoclaw.yaml` and `dante-nim-nemohermes.yaml`: check the NGC catalog or official NVIDIA NIM model documentation for the selected model and host CPU architecture, then pin `tasks.deploy-nim.image` to the exact tag. Do not generate NIM workspaces with a broad `:latest` tag unless the operator explicitly asks for it. The standard generated DGX Spark Nemotron 3.5 Lightning path uses `nvcr.io/nim/nvidia/nemotron-3.5-lightning-30b-a3b:2.0.13`. If Docker starts downloading layers for an exact tag but then fails, the reference resolved; check NGC entitlement, API-key scope, and org/account access to the NIM repository.
- Set `nim_served_model_name` to the same alias used by `deploy-nemoclaw.inference_model`, `deploy-nemohermes.inference_model`, and direct NIM AIPerf targets.
- Use `listen_host: "0.0.0.0"` and `inference_endpoint_url: "http://host.openshell.internal:8000/v1"` so the OpenShell sandbox can reach NIM directly.
- Keep NIM `nim_args` empty unless the selected NIM image documentation lists supported server flags.
- Keep `request_body_overrides.chat_template_kwargs.enable_thinking: false` on Qwen NIM AIPerf direct and agent targets. Without it, Qwen NIM can return `content: null` plus `reasoning_content` until `finish_reason: length`, which OpenClaw reports as `incomplete_result`.
- For large NIM models, set `startup_timeout_seconds: 3600`, preserve `nim-cache`, and use `max_retries: 2` with `retry_duration: 30s`; first-run deployments can spend the initial readiness window downloading `.safetensors` shards before `/v1/models` becomes ready.

For vLLM:

- Use `listen_host: "0.0.0.0"` and `inference_endpoint_url: "http://host.openshell.internal:8000/v1"` so the OpenShell sandbox can reach vLLM directly.
- Use the Lightning Spark backend settings in [model-versions.md](model-versions.md). Enable automatic tool choice with `qwen3_coder` and separate reasoning with `nemotron_v3`; default chat-template thinking to false for short smoke requests.
- Keep `use_host_ipc: true` unless the host has a reason to avoid host IPC.

For Ollama:

- Bind Ollama to `127.0.0.1:11434` and configure `inference_endpoint_url: "http://127.0.0.1:11434"`; NemoClaw owns authenticated sandbox proxy access.
- Preload at least one model if the downstream workflow expects `/api/tags` to show a model immediately.
- Set `ollama_require_tools: false` for the generated Nemotron Ollama path so NemoClaw accepts chat-capable models that do not satisfy its strict structured tool-call probe.
- DANTE applies a source patch to affected cloned NemoClaw refs before `install.sh` builds the CLI so `NEMOCLAW_OLLAMA_REQUIRE_TOOLS=0` relaxes both the early capability check and the later strict chat-completions tool-call probe.

For AIPerf:

- The remote host must already have `python3`, Docker, and NVIDIA Container Toolkit. DANTE runs AIPerf through the configured NGC container by default, which avoids host Python package installs on DGX Spark and EC2 hosts.
- Put `NGC_API_KEY` or `NVIDIA_API_KEY` in `.env` when pulling `nvcr.io` AIPerf container images. Dante logs in with Docker `--password-stdin` before pulling, so the key does not appear in task arguments or reports.
- Set `targets` and `tokenizers` explicitly. Do not leave endpoint URLs or models blank expecting AIPerf to infer them from `deploy-ollama`, `deploy-vllm`, or `deploy-nim`; individual task retry does not preserve that runtime deploy result context.
- Compare runs with the same tokenizer, prompt shape, input tokens, and output tokens across runtimes.
- Use `performance-profiles.md` to choose between smoke, short comparison, latency shape, throughput sweep, long context/output, and full matrix profiles. Generated standard workspaces use short comparison by default; use smoke only for quick wiring checks.
- Generated standard workspaces set `header_proxy_timeout_seconds: 300` for OpenClaw header-injection targets and pass `--no-server-metrics` to AIPerf so the benchmark does not fail on optional server metrics probes.

For AWS SSM:

- Keep `provision-nemoclaw-vm` and all SSH-dependent follow-on tasks in one workflow when `ssh_connection_method` is `auto` or `aws-ssm`; the SSM port forward is owned by the running Dante process.
- Mount `$HOME/.aws` into `/root/.aws` for workflows that need provisioning, deprovisioning, or SSM port forwarding, especially when `aws.profile` uses AWS SSO.
- If cleanup happens in a later process and the VM is private-only, first recreate a TCP SSH path by re-running provision against the same workspace state or by starting an operator-managed tunnel.

## Container Run Commands

Container names are workspace-scoped. Use `dante-local-run-spark1`,
`dante-local-run-spark2`, or `dante-local-run-csp` for all workflows in that
workspace, including NemoClaw/OpenClaw, NemoHermes, custom one-off task
sequences, and destroy paths. Do not add agent, workflow, or custom suffixes;
run only one active Dante container per workspace name at a time.

Source a helper instead of repeating the full Docker invocation for every
workflow:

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
    --publish 127.0.0.1:8888:8888 \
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
```

For CSP/AWS workspaces, authenticate or refresh AWS SSO on the host first, then
add a read-only mount of the full AWS directory and switch the workspace/container
names in the helper. Omit `:ro` only when a credential process inside the
container must refresh files under `$HOME/.aws`:

```bash
export WORKSPACE="$HOME/nemoclaw_workspace_csp"
# add to docker run: -v "$HOME/.aws:/root/.aws:ro"
# use: --name dante-local-run-csp
```

Run common named workflows with the helper:

```bash
run_dante dante-ollama-nemoclaw.yaml deploy-nemoclaw-with-ollama
run_dante dante-vllm-nemoclaw.yaml deploy-nemoclaw-with-vllm
run_dante dante-nim-nemoclaw.yaml deploy-nemoclaw-with-nim

run_dante dante-ollama-nemohermes.yaml deploy-nemohermes-with-ollama
run_dante dante-vllm-nemohermes.yaml deploy-nemohermes-with-vllm
run_dante dante-nim-nemohermes.yaml deploy-nemohermes-with-nim
```

Run the matching destroy workflow after each manual deploy:

```bash
run_dante dante-ollama-nemoclaw.yaml destroy-nemoclaw-with-ollama
run_dante dante-vllm-nemohermes.yaml destroy-nemohermes-with-vllm
```

To resume the latest failed or interrupted workflow after fixing the issue,
rerun the same provider config and workflow with `--resume`. Dante selects the
latest compatible incomplete `reports/<run-id>/` directory and restores the
successful boundary checkpoint before the recorded task:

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

For one-off custom task ordering, use `run_dante_exec` and pass the task
sequence directly instead of adding another named workflow:

```bash
run_dante_exec dante-ollama-nemoclaw.yaml provision-nemoclaw-vm deploy-ollama connect-nemoclaw-vm deploy-nemoclaw validate-nemoclaw agent-eval aiperf archive-nemoclaw-run
run_dante_exec dante-ollama-nemohermes.yaml provision-nemoclaw-vm deploy-ollama connect-nemoclaw-vm deploy-nemohermes validate-nemoclaw agent-eval aiperf archive-nemoclaw-run
```

For an already-provisioned EC2 VM, keep the same helper and add
`-e DANTE_SSH_IPADDRESS="<reachable-ip-or-dns>"` to the `docker run` command.
For Spark1 and Spark2 parallel runs, source the helper in two terminals with the
corresponding `WORKSPACE` and `--name` values.

To run Hermes instead of NemoClaw, use the same helper with the matching
provider/agent config and workflow. The shared validator detects Hermes, checks
the NemoHermes API and dashboard, skips OpenClaw-only probes, and publishes the
Hermes dashboard proxy link instead of the OpenClaw dashboard link.

## Latest Report Analysis

Use structured report files before raw logs:

```bash
latest="$(find "$WORKSPACE/reports" -mindepth 1 -maxdepth 1 -type d | sort | tail -n1)"
echo "$latest"
jq '.status, .started_at, .ended_at, .tasks' "$latest/engine/report.json"
jq -r '.. | objects | select(.level? == "ERROR") | [.timestamp, .message] | @tsv' "$latest/engine/log.json"
jq -r '.. | objects | select(.level? == "WARN") | [.timestamp, .message] | @tsv' "$latest/engine/log.json"
jq '.' "$latest/engine/stats.json"
```

If AIPerf ran, interpret the benchmark using `performance-profiles.md` before
summarizing it. Read `benchmark/aiperf-summary.json`,
`benchmark/aiperf-metrics.json`, and every retained
`benchmark/aiperf-artifacts/**/profile_export_aiperf.json` or `.csv` file.
Verify raw AIPerf output before calling a run successful: a Dante wrapper
success with null latency/throughput metrics or raw `error_summary` entries is
not a valid benchmark result. At minimum, report the chosen profile, matrix
size, successful/failed run counts, latency percentiles, TTFT, inter-token
latency, throughput, error counts, and whether output-token mismatch warnings
limit comparability.

When publishing visualizer-ready analysis into
`reports/<run-id>/analysis/perf-summary.html`, make the first AIPerf table a
compact primary-cell table before any raw-field drill-down. Use this column
order:

```markdown
| Run | Target | Conc. | Status | Failed req. | Req/s | Out tok/s | Tok/s/user | p50 latency | p90 latency | p50 TTFT | p90 TTFT |
| --- | --- | ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Spark1 | `nim-direct` | 1 | success | 0 | 0.332 | 42.50 | 42.50 | 2.97 s | 3.37 s | 2.97 s | 3.37 s |
```

For Spark comparison pages, use `Spark1` and `Spark2` in the `Run` column. For
single-workspace pages, still include the `Run` column with the workspace label.
Only include targets configured in the archived workflow's AIPerf summary or
task config. Do not add direct-provider, OpenClaw, or Hermes rows solely because
they are useful comparison targets. If a configured primary target appears in
the archived target list but has no result row, keep a row for that configured
target with status `not run` and `n/a` metrics.
In the visualizer iframe, start the body with this table inside a white card and
do not duplicate the manifest title above it. Style it like the Dante visualizer:
muted gray header band, thin horizontal row separators, dense cell padding, bold
row text, and rounded green/yellow/red status pills. Preserve the complete
normalized AIPerf fields in a separate minutiae table below the compact
primary-cell table.

For all-provider workflows, produce a provider-by-provider summary for Ollama,
vLLM, and NIM. Compare providers only when each provider has retained AIPerf
artifacts with non-null latency and throughput metrics. If only the final
provider's AIPerf summary is present in the bundle, state that cross-provider
benchmark comparison is incomplete and treat deploy/runtime metrics as
supporting context only.

For OpenClaw dashboard or chat failures, collect:

```bash
ssh <ssh-user>@<target-host> 'docker ps -a'
ssh <ssh-user>@<target-host> 'docker logs --tail 200 nim 2>/dev/null || true'
ssh <ssh-user>@<target-host> 'docker logs --tail 200 vllm 2>/dev/null || true'
ssh <ssh-user>@<target-host> 'docker logs --tail 200 ollama 2>/dev/null || true'
ssh <ssh-user>@<target-host> 'curl -sS http://127.0.0.1:8000/v1/models || true'
ssh <ssh-user>@<target-host> 'curl -sS http://127.0.0.1:18789/ | head || true'
```

Redact tokens in dashboard URLs before sharing output publicly.

## Cleanup

Only remove old report folders when the user requests cleanup:

```bash
latest="$(find "$WORKSPACE/reports" -mindepth 1 -maxdepth 1 -type d | sort | tail -n1)"
find "$WORKSPACE/reports" -mindepth 1 -maxdepth 1 -type d ! -path "$latest" -print
```

After confirming the list, remove them:

```bash
find "$WORKSPACE/reports" -mindepth 1 -maxdepth 1 -type d ! -path "$latest" -exec rm -rf {} +
```

## Cache defaults and short validation

Normal Spark destroy retains local agent images, BuildKit layers, provider model
volumes, cleaned Git source and dedicated installer downloads. No private image
registry is required for repeated deployment on the same host. Runtime state,
credentials and device identities are removed. Explicit `purge-*` workflows also
remove agent images, checkout and dedicated downloads; they never globally prune
Docker/BuildKit or remove provider model volumes implicitly.

For quick all-provider validation use `dante-demo-all-nemoclaw.yaml` with
`deploy-nemoclaw-all`. Its demo profile runs one non-streaming request per direct
and agent target, no warmup and no forced AIPerf image pull. It still performs
agent efficacy checks and archives each provider before cleanup. Preserve each
provider archive before the next provider overwrites the current report bundle.
This is a smoke validation, not a throughput benchmark.
