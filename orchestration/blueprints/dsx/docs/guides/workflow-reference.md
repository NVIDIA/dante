# Dante Workflow File Reference

The Dante workflow file (commonly named `dante.yaml`) is the primary configuration file that defines how Dante executes workflows. This file contains all the configuration options for tasks, clients, global settings, and workflow definitions.

Dante loads `dante.yaml` from the workspace by default. Use `--config <file-name>` to select a different workflow file in the same workspace, such as `dante-ollama-nemoclaw.yaml`, `dante-vllm-nemoclaw.yaml`, `dante-nim-nemohermes.yaml`, `dante-all-nemoclaw.yaml`, or `dante-all-nemohermes.yaml`. The config override is intentionally a file name, not an arbitrary path, so relative paths, reports, and workspace state still resolve from the same workspace directory. Generated NemoClaw workspaces use provider-plus-agent `dante-<provider>-<agent>.yaml` files and should pass `--config` explicitly.

## Table of Contents

- [File Structure](#file-structure)
- [Global Configuration](#global-configuration)
- [Client Configurations](#client-configurations)
- [Task Configurations](#task-configurations)
- [Workflow Definitions](#workflow-definitions)
- [Task Control Configuration](#task-control-configuration)
- [Environment Variables](#environment-variables)
- [Examples](#examples)

## File Structure

A Dante workflow file follows this basic structure:

```yaml
global:
  # Global configuration settings
  
# Client-specific configurations
tofu: {}
aws: {}
aks: {}
ngc: {}
ssh: {}
k8s: {}

# Task configurations
tasks:
  task-name: {}

# Workflow definitions
workflows:
  workflow-name:
    - name: task-name
    - name: task-name
      config:
        task_field: task-value
```

## Global Configuration

The `global` section contains configuration that applies to the entire workflow execution.

### Global Configuration Options

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `environment` | string | - | The environment to use for deployment. Valid values: `aks`, `eks`, `nvcf`, `nvcf-byoc`, `microk8s`, `generic-k8s`, `noop` |
| `logging.level` | string | `debug` | Log level. Valid values: `debug`, `info`, `notice`, `warn`, `error` |
| `logging.structured` | boolean | `null` | Enable structured logging. If not set, auto-detects strategy |
| `logging.stream_capture_max_bytes` | integer | `1048576` | Maximum stdout/stderr bytes retained in `log.json` per task attempt |
| `exec_mode` | string | `standard` | Execution mode. Valid values: `standard`, `dry-run`, `record` |
| `dry_run_action_log_enabled` | boolean | `true` | Write the standalone dry-run JSONL action artifact. Set `false` when the run report is the sole required record |
| `block_on_exit` | string | `""` | Whether to block when workflow ends. Options: `never`, `always`, or check web ports |
| `defaults` | map | `{}` | Default values that can be inherited by task configurations |

### Global Services Configuration

#### Logging Configuration

```yaml
global:
    logging:
        level: info
```

#### Visualizer Configuration

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true                   # Enable the visualizer service
    host: "127.0.0.1"               # Host to bind the visualizer to
    port: 8888                      # Port for the visualizer service
    theme: "light"                  # Visualizer theme: "light" or "dark"
    report-file: "/path/to/report"  # Optional: visualize specific report file
```

#### Streamer Configuration

```yaml
global:
  streamer:
    enabled: true                   # Enable the streamer service
    host: "127.0.0.1"               # Host to bind the streamer to
    port: 8080                      # Port for the streamer service
    show_controls: false            # Show streaming controls
    media_server_override: ""       # Override ICE candidate from kit app
    media_port_override: 0          # Override media port from kit app
```

#### Proxy Configuration

```yaml
global:
  proxy:
    enabled: true                    # Enable the proxy service
    host: "127.0.0.1"              # Host to bind the proxy to
    port: 8844                      # Port for the proxy service
```

#### Reporter Configuration

```yaml
global:
  reporter:
    # Configuration for report generation
    # See report_generator package for available options
```

## Client Configurations

Client configurations provide settings for external tools and services that Dante uses.

### Tofu Configuration

[Dante Docs: Tofu Client](https://github.com/NVIDIA/dante/blob/main/orchestration/engine/docs/pages/docs/Clients/tofu.md)

```yaml
tofu:
  iac_directory: "../../iac"         # Path to infrastructure as code directory
  state_file: "./tmp/mnt/state.tfstate"  # Path to Terraform state file
```

### AWS Configuration

[Dante Docs: AWS Client](https://github.com/NVIDIA/dante/blob/main/orchestration/engine/docs/pages/docs/Clients/aws.md)

```yaml
aws:
  region: "us-west-2"               # AWS region
  profile: "default"                # AWS shared config profile
  sdk_load_config: true             # Enables shared config loading
  shared_config_file: "/root/.aws/config"
```

For containerized provider access, prefer mounted provider config stores over
passing cloud credentials as Docker environment variables. The workflow file
should contain non-secret selectors such as profiles, regions, projects, or
subscriptions; credential material should remain in the host-side config store
or a CI-generated config directory mounted into the Dante container. For AWS
SSO profiles, mount the whole `$HOME/.aws` directory so the SSO cache is
available in addition to `config`.

| Provider | Container mount | Workflow selectors | Provider env or args |
| --- | --- | --- | --- |
| AWS | `$HOME/.aws` to `/root/.aws` | `aws.profile`, `aws.region`, `aws.shared_config_file` | `AWS_PROFILE`, `AWS_REGION`, `AWS_CONFIG_FILE`, `--profile`, `--region` |
| GCP | `$HOME/.config/gcloud` to `/root/.config/gcloud` | `gcp.project`, `gcp.account`, `gcp.config_dir` or `gcp.application_credentials_file` | `CLOUDSDK_CONFIG`, `GOOGLE_APPLICATION_CREDENTIALS`, `GOOGLE_CLOUD_PROJECT`, `--project` |
| Azure | `$HOME/.azure` to `/root/.azure` | `aks.subscription_id`, `aks.tenant_id`, future `azure.config_dir` | `AZURE_CONFIG_DIR`, `ARM_SUBSCRIPTION_ID`, `ARM_TENANT_ID`, `--subscription` |

### Azure (AKS) Configuration

[Dante Docs: AKS Client](https://github.com/NVIDIA/dante/blob/main/orchestration/engine/docs/pages/docs/Clients/aks.md)

```yaml
aks:
  location: "eastus"                # Azure region
  resource_group_name: "rg-dante"   # Resource group name
  subscription_id: ""               # Azure subscription ID
  tenant_id: ""                     # Azure tenant ID
  client_id: ""                     # Azure client ID
  client_secret: ""                 # Azure client secret
```

### NGC Configuration

[Dante Docs: NGC Client](https://github.com/NVIDIA/dante/blob/main/orchestration/engine/docs/pages/docs/Clients/ngc.md)

```yaml
ngc:
  org: "your-ngc-org"               # NGC organization
  api_key: ""                       # NGC API key
  team: "rcs"                       # NGC team (optional)
```

### NVCF Configuration

[Dante Docs: NVCF Client](https://github.com/NVIDIA/dante/blob/main/orchestration/engine/docs/pages/docs/Clients/nvcf.md)

```yaml
nvcf:
  mode: "ngc"                       # Mode: "ngc" or "direct"
  admin_token: ""                   # Admin token for self-hosted control planes
  nca_id: "nvcf-default"            # NCA ID for direct API calls
  grpc_endpoint:
    scheme: "https://"
    host: "grpc.nvcf.nvidia.com"
    port: 443
  api_endpoint:
    scheme: "https://"
    host: "api.nvcf.nvidia.com"
    port: 443
```

### SSH Configuration

[Dante Docs: SSH Client](https://github.com/NVIDIA/dante/blob/main/orchestration/engine/docs/pages/docs/Clients/ssh.md)

```yaml
ssh:
  ssh_key_path: "~/.ssh/id_rsa"    # Path to SSH private key
  # Additional SSH configuration options
```

### Kubernetes Configuration

[Dante Docs: Kubernetes Client](https://github.com/NVIDIA/dante/blob/main/orchestration/engine/docs/pages/docs/Clients/k8s.md)

```yaml
k8s:
  kubeconfig_path: ""               # Path to kubeconfig file
  # Additional Kubernetes configuration options
```

## Task Configurations

The `tasks` section contains configuration for individual tasks that can be executed as part of workflows.

### Available Tasks

| Task Name | YAML Key | Description |
|-----------|----------|-------------|
| Agent Eval | `agent-eval` | Run deterministic task-efficacy scenarios against OpenClaw, Hermes, or direct provider endpoints |
| AIPerf | `aiperf` | Benchmark OpenAI-compatible NemoClaw runtime endpoints and publish normalized metrics to the visualizer |
| Archive NemoClaw Run | `archive-nemoclaw-run` | Create a self-contained NemoClaw run evidence bundle with completeness and redaction checks |
| Validate Nemo Deep Code | `validate-nemo-deep-code` | Validate NemoClaw's Deep Code Agent through the `dcode` CLI inside the OpenShell sandbox |
| CSP Diff | `csp-diff` | Compare cloud service provider configurations |
| Deploy Infrastructure | `setup-infra` | Deploy cloud infrastructure |
| Deploy Kubernetes | `deploy-k8s` | Deploy Kubernetes clusters |
| Deploy NICo | `deploy-nico` | Deploy a complete NICo lab: source, images, cluster, configuration, prerequisites, Core, REST, Flow, and site-agent releases, optional DPF, simulator, and VM stages, then diagnose, validate, and analyze. See [Deploy NICo](../tasks/deploy-nico.md) |
| Deploy RMS | `deploy-rms` | Install a DANTE-owned RMS Helm release alongside NICo; runs after `deploy-nico`. See [Deploy RMS](../tasks/deploy-rms.md) |
| Populate Mock AI Factory Data | `populate-mock-aifactory-data` | Seed deterministic demo resources across all NICo domain PostgreSQL databases |
| Destroy Mock AI Factory Data | `destroy-mock-aifactory-data` | Remove the matching deterministic demo resources without deleting unrelated data |
| Deploy OpenShell | `deploy-openshell` | Install OpenShell binaries where NemoClaw expects them |
| Deploy NemoClaw | `deploy-nemoclaw` | Install NemoClaw on a DGX Spark or provisioned GPU VM over SSH |
| Deploy NIM | `deploy-nim` | Run NVIDIA NIM as a Docker-hosted OpenAI-compatible local inference provider for OpenClaw |
| Deploy Ollama | `deploy-ollama` | Run Ollama as a Docker-hosted local inference provider for OpenClaw |
| Deploy vLLM | `deploy-vllm` | Run vLLM as a Docker-hosted local inference provider for OpenClaw |
| Destroy Kubernetes | `destroy-k8s` | Destroy Kubernetes clusters |
| Destroy NICo | `destroy-nico` | Tear down a NICo lab created by `deploy-nico` in reverse dependency order. See [Destroy NICo](../tasks/destroy-nico.md) |
| Destroy RMS | `destroy-rms` | Uninstall the DANTE-owned RMS release and retain persistent data; runs between the `applications` and `infrastructure` phases of `destroy-nico`. See [Destroy RMS](../tasks/destroy-rms.md) |
| Destroy NemoClaw | `destroy-nemoclaw` | Remove a NemoClaw install and restore task-managed host state |
| Destroy NIM | `destroy-nim` | Remove the task-managed NIM container and optional model cache volume |
| Destroy OpenShell | `destroy-openshell` | Remove OpenShell binaries installed by Dante |
| Destroy Ollama | `destroy-ollama` | Remove the task-managed Ollama container and optional model volume |
| Destroy vLLM | `destroy-vllm` | Remove the task-managed vLLM container and optional Hugging Face cache volume |
| Dummy | `dummy` | Placeholder task for testing |
| Get Kube Config | `get-kube-config` | Retrieve Kubernetes configuration |
| Get Kube Logs | `get-kube-logs` | Retrieve Kubernetes logs |
| Provision NemoClaw VM | `provision-nemoclaw-vm` | Create an AWS GPU VM for NemoClaw through OpenTofu |
| Quota Check | `quota-check` | Check cloud service quotas |
| Remove Infrastructure | `remove-infra` | Remove cloud infrastructure |
| Deprovision NemoClaw VM | `deprovision-nemoclaw-vm` | Remove an AWS GPU VM created for NemoClaw |
| Validate NemoClaw | `validate-nemoclaw` | Run Dante post-install validation independently from raw NemoClaw deploy |
| Terraform Apply | `terraform-apply` | Apply Terraform configurations |
| Terraform Destroy | `terraform-destroy` | Destroy Terraform-managed resources |
| Test Streaming Network | `test-streaming-network` | Test network connectivity for streaming |
| Validate Application | `validate-application` | Validate application deployment |
| Validate Artifact Repos | `validate-artifact-repos` | Validate artifact repositories |
| Validate KAS | `validate-kas` | Validate Kit Application Streaming |
| Validate Kubernetes | `validate-k8s` | Validate Kubernetes cluster |
| Validate System | `validate-system` | Validate system components |

### Task Configuration Example

```yaml
tasks:
  deploy-k8s:
    skip: false                     # Whether to skip this task
    environment: "aks"              # Environment-specific configuration
    cluster_name: "dante-cluster"   # Name of the cluster
    gpu_nodes: 1                    # Number of GPU nodes
    output_kubeconfig: "./tmp/kubeconfig.yaml"
    
    # Environment-specific sub-configurations
    aks:
      base_domain: "nvidia.com"
      location: "eastus"
      resource_group_name: "rg-dante"
```

## Workflow Definitions

The `workflows` section defines named workflows that can be executed by Dante.

### Workflow Structure

```yaml
workflows:
  deploy:
    - name: quota-check
    - name: deploy-k8s
    - name: validate-k8s
  
  destroy:
    - name: remove-infra
    - name: destroy-k8s
```

Workflow steps may also provide a `config` block. Dante applies that block only
to that invocation of the task, after loading the top-level `tasks` config and
before initializing the task. This is useful when one workflow repeats the same
task with different settings:

```yaml
workflows:
  deploy-nemoclaw-all:
    - name: connect-nemoclaw-vm
    - name: deploy-nemoclaw
      config:
        inference_provider: "ollama"
        inference_model: "nemotron-3-nano:30b"
        inference_endpoint_url: "http://host.openshell.internal:11434"
    - name: deploy-nemoclaw
      config:
        inference_provider: "vllm"
        inference_model: "nvidia/NVIDIA-Nemotron-Nano-9B-v2"
        inference_endpoint_url: "http://host.openshell.internal:8000/v1"
```

### Predefined Workflows

Dante provides several predefined workflows for common operations:

- **`deploy`**: Complete deployment workflow
- **`destroy`**: Complete destruction workflow
- **`validate`**: Validation workflow

## Task Control Configuration

Each task can have control configuration that determines how it's executed.

### Task Control Options

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `skip` | boolean | `false` | Whether to skip this task |
| `max_retries` | integer | `1` | Maximum number of retry attempts |
| `min_successes` | integer | `1` | Minimum successful executions required |
| `retry_duration` | duration | `1s` | Delay between retry attempts |
| `num_executions` | integer | `0` | Number of times to execute (0 = use min_successes) |
| `run_when` | string | `healthy` | When to run the task. Options: `healthy`, `unhealthy`, `always`, `never` |

### Task Control Example

```yaml
tasks:
  validate-nemoclaw:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s

  agent-eval:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s

  validate-nemo-deep-code:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s

  aiperf:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s

  archive-nemoclaw-run:
    max_retries: 3
    min_successes: 1
    retry_duration: 10s
    run_when: always
```

Use `run_when: always` for reporting or cleanup tasks that should still run
after an earlier task fails. Keep deploy, validation, and benchmark tasks on the
default `run_when: healthy` unless a workflow intentionally continues through
failures.

## Environment Variables

Dante supports configuration via environment variables. Environment variables follow the pattern `DANTE_<SECTION>_<FIELD>`.

### Environment Variable Examples

```bash
# Global configuration
export DANTE_GLOBAL_LOGGING_LEVEL=info
export DANTE_GLOBAL_ENVIRONMENT=eks

# Task configuration
export DANTE_TASKS_DEPLOYK8S_CLUSTER_NAME=my-cluster
export DANTE_TASKS_DEPLOYK8S_GPU_NODES=2

# Client configuration
export DANTE_AWS_REGION=us-east-1
export DANTE_NGC_ORG=my-org
export DANTE_NGC_API_KEY=my-api-key
```

### Environment Variable Aliases

Some fields support environment variable aliases for convenience:

```bash
# These are equivalent:
export DANTE_TASKS_DEPLOYK8S_CLUSTER_NAME=my-cluster
export DANTE_TASKS_DEPLOYK8S_CLUSTERNAME=my-cluster
```

## Examples

### Basic AKS Deployment

```yaml
global:
  environment: "aks"
  logging:
    level: debug
    structured: false
  visualizer:
    enabled: true
  defaults:
    environment: "aks"
    version: "1.9.0"
    aks:
      location: "eastus"
      resource_group_name: "rg-aksdante"

tofu:
  iac_directory: "../../iac"
  state_file: "./tmp/mnt/aks-test.tfstate"

ngc:
  org: "your-ngc-org"
  api_key: ""

aks:
  location: "eastus"
  resource_group_name: ""
  subscription_id: ""
  tenant_id: ""
  client_id: ""
  client_secret: ""

tasks:
  quota-check:
    skip: false
  
  deploy-k8s:
    skip: false
    environment: "aks"
    cluster_name: "aksdante"
    gpu_nodes: 1
    output_kubeconfig: "./tmp/kubeconfig.yaml"
    aks:
      base_domain: "nvidia.com"
  
  destroy-k8s: {}
  
  validate-k8s:
    skip: true
```

### EKS Deployment with TLS

```yaml
global:
  logging:
    level: debug
    structured: false
  environment: "eks"
  visualizer:
    enabled: true
  defaults:
    version: "1.9.0"
    tls:
      enabled: true
    cluster_name: "tls-test"

tofu:
  iac_directory: "../../iac"
  state_file: "./tmp/mnt/tls-test.tfstate"

ngc:
  org: "your-ngc-org"

aws:
  region: "us-west-2"

tasks:
  quota-check:
    enabled: true
  
  deploy-k8s:
    skip: false
    tls:
      type: "literal"
      key_path: ./tmp/certs/config/live/example.com/privkey.pem
      chain_path: ./tmp/certs/config/live/example.com/fullchain.pem
      cert_path: ./tmp/certs/config/live/example.com/cert.pem
    eks:
      base_domain: "example.com"
      tls_enabled: true
      aws_region: "us-west-2"
  
  destroy-k8s: {}
  
  validate-k8s:
    skip: true
```

### NVCF Streaming Function

```yaml
global:
  environment: "nvcf"

ngc:
  org: "your-ngc-org"
  api_key: ""
  team: "rcs"

tasks:
  setup-infra:
    nvcf:
      streaming_function_name: ""
      streaming_container_image: "nvcr.io/your-ngc-org/your-streaming-app:latest"
      container_environment:
        - key: "NVDA_KIT_NVCF"
          value: "true"
        - key: "OMNICLIENT_HTTP_VERBOSE"
          value: "1"
        - key: "NVDA_KIT_USD_URL"
          value: "https://omniverse-content-production.s3.us-west-2.amazonaws.com/Samples/Examples/2024_1/Rendering/Marbles/Marbles_Assets.usd"
        - key: "NVDA_KIT_FULLSCREEN_VIEWPORT"
          value: "is-set"
  
  deploy-nvcf-function:
    deployment_specification:
      instance_type: "DGX-CLOUD.GPU.L40_1x"
      gpu: "L40"
      min_instances: "3"
      max_instances: "3"
      clusters: ["your-nvcf-cluster"]
  
  validate-kas:
    frame_capture:
      capture_frame: true
      capture_browsers:
        - "firefox"
        - "chromium"
  
  test-streaming-network:
    concurrent_clients: 3
    test_duration: "30s"
    num_executions: 1
```

### Running Dante without host network

Dante can be run in a container locally without relying on the host network if your machine is not equipped to do that. The visualizer and UI can be forwarded directly to your browser. Here is an example of adding that configuration to your dante.yaml file:

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    port: 8888
    host: "0.0.0.0"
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
      local_port: 19119
    openapi_proxy:
      enabled: true
      path: "/proxy/nico-openapi/"
      local_host: "127.0.0.1"
      local_port: 8091
    nico_ui:
      enabled: true
      path: "/nico-ui/"
      data_mode: live
      organization: test-org
      nico_api_base_path: "/proxy/nico-rest/"
      # Optional trusted-lab draft, automatically fills Add expected machine:
      # Defaults to the workspace; set an approved root for external drafts:
      # prepared_files_root: /absolute/path/to/trusted-drafts
      # prepared_machine_file: /absolute/path/to/trusted-drafts/expected-machine.json
      development_auth:
        enabled: true
        client_id: ncx-service
        client_secret: "" # Set NICO_DEV_CLIENT_SECRET in the protected runner environment.
        admin_password: "" # Set NICO_DEV_ADMIN_PASSWORD when administrator access is needed.
      kubernetes_status: true
      kubernetes_api_base_path: "/proxy/nico-k8s/"
    nico_kubernetes_proxy:
      enabled: true
      path: "/proxy/nico-k8s/"
      local_host: "127.0.0.1"
      local_port: 18001
    nico_rest_proxy:
      enabled: true
      path: "/proxy/nico-rest/"
      local_host: "127.0.0.1"
      local_port: 18388
    temporal_proxy:
      enabled: true
      path: "/proxy/nico-temporal/"
      local_host: "127.0.0.1"
      local_port: 18088
    keycloak_proxy:
      enabled: true
      path: "/proxy/nico-keycloak/"
      local_host: "127.0.0.1"
      local_port: 18082
  streamer:
    port: 8080
    enabled: true
    host: "0.0.0.0"
```

Then when you run the Docker container, forward the configured ports and mount
the workspace containing `dante.yaml`:

```bash
WORKSPACE="$PWD"

docker run --rm -it \
  -p 127.0.0.1:8888:8888 \
  -p 127.0.0.1:8080:8080 \
  --mount type=bind,source="$WORKSPACE",target=/workspace \
  dante-local-run:latest \
  execute --workspace /workspace --config dante.yaml
```

### MCP discovery

MCP is disabled by default. Enable its six read-only discovery, example, template,
and sanitized configuration tools explicitly when connecting an MCP client:

```yaml
global:
  block_on_exit: always
  visualizer:
    enabled: true
    host: 127.0.0.1
    port: 8888
    mcp:
      enabled: true
```

| Parameter | Default | Description |
| --- | --- | --- |
| `global.visualizer.mcp.enabled` | `false` | Register `/api/mcp` for read-only MCP discovery. Disabled endpoints return 404. MCP does not execute workflows. |

MCP uses SDK schema validation and a 4 MiB HTTP request limit. Document lookup
names are limited to 128 UTF-8 bytes, without path separators or control
characters. Embedded documents must be valid UTF-8 and at most 1 MiB each;
serialized tool responses are limited to 4 MiB. These bounds preserve valid
YAML, URLs, and documentation content.

For Docker, bind the Visualizer to `0.0.0.0` inside the container and publish its
port on host loopback, for example `-p 127.0.0.1:8888:8888`.

### Prepared Expected Machine draft

| Parameter | Default | Description |
| --- | --- | --- |
| `global.visualizer.nico_ui.prepared_files_root` | Workspace directory | Absolute approved directory for both prepared JSON drafts. File paths must stay within it, including symlink resolution. Set an explicit root when trusted drafts live outside the workspace. |
| `global.visualizer.nico_ui.prepared_machine_file` | Empty (disabled) | Absolute server-local path inside `prepared_files_root` to one Expected Machine create-request JSON object, at most 64 KiB. Requires `data_mode: live` and `development_auth.enabled: true`. |
| `global.visualizer.nico_ui.prepared_os_file` | Empty (disabled) | Absolute server-local path inside `prepared_files_root` to a prepared Operating System JSON draft, at most 64 KiB. Served only in live development-auth mode when preparing an onboarding CLI command. |
| `global.visualizer.nico_ui.cli_download_directory` | Empty (disabled) | Directory containing platform-specific nicocli binaries for terminal setup. Serves only the four supported filenames and their SHA-256 manifest; does not execute commands. |
| `global.visualizer.nico_ui.instance_ssh_user` | `rocky` | Default guest username in the final onboarding connection command. |
| `global.visualizer.nico_ui.instance_ssh_jump_host` | Empty (direct SSH) | SSH alias on the user's computer for an isolated lab connection helper. |
| `global.visualizer.nico_ui.instance_ssh_helper` | Empty | Absolute path on that host to a helper accepting `--address` and `--user`. Commands are only prepared for the user's terminal. |

Prepared draft endpoints accept GET only and reject cross-origin/cross-site
browser requests and untrusted Host headers. They permit loopback names and the
configured Visualizer hostname; wildcard listeners do not trust arbitrary
hostnames. Forwarded headers do not grant trust. Both draft types require live
mode and explicit development authentication. URLs are advertised only when
the corresponding draft is enabled and configured.

When configured, opening **Add expected machine** automatically fills an editable
draft. The operator must review and submit it to create a resource. Include
`bmcMacAddress`, `chassisSerialNumber` and a boolean `isDpfEnabled`; `siteId` may
be omitted to use the selected authorized Site. Other supported fields follow
the Expected Machine create request, including optional BMC credentials.
The file is read on demand, not embedded in JavaScript or runtime configuration,
and responses are marked `no-store`. Its contents are accessible to users who
can reach the trusted development UI. Use disposable lab credentials, restrict
Visualizer access and keep the file private on the server. This option works
on Mac and Linux; **Use another file** remains available in the dialog.

## Running Dante with Workflow Files

### Using Just Commands

```bash
# Deploy a workspace
just dante-deploy ./workspaces/my-workspace

# Destroy a workspace
just dante-destroy ./workspaces/my-workspace

# Execute a specific workflow
just dante-execute deploy ./workspaces/my-workspace
```

### Using Dante Directly

```bash
# Execute a workflow
dante execute --workspace ./workspaces/my-workspace --workflow deploy

# Execute a specific workflow
dante execute --workspace ./workspaces/my-workspace --workflow my-workflow

# Execute a workflow from a provider-plus-agent config in the same workspace
dante execute --workspace ./workspaces/my-workspace --config dante-vllm-nemoclaw.yaml --workflow deploy-nemoclaw-with-vllm

# Resume the latest compatible failed or interrupted run
dante execute --workspace ./workspaces/nemoclaw-workspace --config dante-ollama-nemoclaw.yaml --workflow deploy-nemoclaw-with-ollama --resume

# Rerun a selected task and everything after it in an exact report
dante execute --workspace ./workspaces/nemoclaw-workspace --config dante-ollama-nemoclaw.yaml --workflow deploy-nemoclaw-with-ollama --resume-report <run-id> --resume-from deploy-nemoclaw
```

New engine reports, logs, metrics, cursors and checkpoints are written with
owner-only file permissions (`0600`) and private output directories (`0700`).
Existing files being replaced receive the restrictive mode as well. Historical
reports that are not rewritten are not automatically scrubbed or migrated.

Credential fields and registered secret values are redacted from diagnostic
exports. Label secret fields with `secret:"true"` and register newly acquired
runtime credentials before logging them; unlabelled, unknown values are not
covered by a universal secret-detection guarantee.

Checkpoints retain opaque references for sensitive recovery values. Their local
recovery store lives in `reports/.dante-private/`, outside individual report
bundles, with owner-only permissions. Checkpoints keep credential references
in a versioned envelope separate from task data; moving the reports directory
together with its sibling store preserves those references. Do not share or archive that private
store. Resume requires the original local store; missing references produce an
explicit error rather than replacing execution credentials with redaction text.
Moving a workspace requires retaining its recovery store and re-establishing
its original absolute report paths, or starting a fresh workflow.

By default, workflow runs create a new report directory. `--resume` selects the
latest failed or incomplete report for the same named workflow and continues at
the task recorded in `workflow-cursor.json`. Use `--resume-report <run-id>` to
select an exact report. Use `--resume-from <task>` to rewind to the checkpoint
immediately before a task; when a name is repeated, select an occurrence such
as `deploy-nemoclaw#2`.

Dante writes an atomic boundary checkpoint before the first task and after
every successful or intentionally skipped task. Each checkpoint contains the
workflow results, successful action-log prefix, lifecycle events, metrics, and
the next task index. Resume restores that prefix into the same report ID,
reruns the selected task from its beginning, and regenerates the same report
artifacts. The earlier failed attempt and anything after the selected boundary
are not retained in the final history. Task names and order must still match;
task configuration can be corrected between attempts. Tasks remain responsible
for being safe and idempotent when rerun.

Only serializable workflow results survive a process restart. If a task returns
an in-process handle such as a running proxy object, resume from the task that
creates that handle so it can reestablish the process-local resource.

NICo Visualizer proxies are restored automatically when resume skips a
checkpointed `deploy-nico` deployment. DANTE reconnects enabled REST, Keycloak,
Kubernetes status, Temporal, and OpenAPI endpoints and checks HTTP connectivity
before continuing. Existing services must still be available: this recovery
does not redeploy services or restart pods, and an unavailable upstream fails
resume with an endpoint-specific error.

Resuming a completed report without `--resume-from` runs no tasks; enabled NICo
Visualizer connections are still restored for browsing the existing deployment. Automatic
selection excludes completed reports, so select one explicitly with
`--resume-report <run-id>` when reopening an existing completed run.

Browser task reruns require a same-origin POST and a non-empty selection from
the trusted configured task allowlist. Static Visualizer instances without a
rerun callback or allowlist reject rerun requests. Loopback binding alone does
not authorize requests from unrelated browser origins.

The standalone `dante visualize` command serves existing reports without
creating another run directory. Its workspace report selector orders canonical
run IDs by timestamp, newest first, while keeping an explicitly selected
historical report distinct from the actual latest report.

### Post-Run Analysis Artifacts

The report visualizer can render post-run analysis generated after a Dante
container exits. Write the analysis into the selected run directory:

```text
reports/<run-id>/analysis/
  manifest.json
  perf-summary.html
  perf-summary.json
```

`manifest.json` should identify the HTML artifact:

```json
{
  "title": "NemoClaw Performance Summary",
  "type": "perf-summary",
  "html": "perf-summary.html",
  "source": "local-agent",
  "created_at": "2026-06-26T00:00:00Z"
}
```

Relaunch Dante against the same workspace with `--resume-report <run-id>`, then
open the Visualizer `Analysis` tab. The visualizer only serves files below
`reports/<run-id>/analysis/` and only allows `.html`, `.json`, `.md`, and `.txt`
artifacts.

## Best Practices

1. **Use meaningful names**: Choose descriptive names for clusters, resource groups, and other resources
2. **Leverage defaults**: Use the `global.defaults` section to avoid repetition
3. **Environment-specific configs**: Use environment-specific sub-configurations for different deployment targets
4. **Skip unnecessary tasks**: Use the `skip` option to avoid running tasks that aren't needed
5. **Version control**: Keep workflow files in version control for reproducibility
6. **Environment variables**: Use environment variables for sensitive information like API keys
7. **Task control**: Configure retry logic and execution conditions appropriately for your use case

## Troubleshooting

### Common Issues

1. **Configuration not found**: Ensure all required fields are set or have defaults
2. **Task skipping unexpectedly**: Check the `skip` field and `run_when` conditions
3. **Environment mismatch**: Verify the `global.environment` setting matches your target
4. **Path resolution**: Use absolute paths or ensure relative paths are correct relative to the workflow file

### Debug Mode

Enable debug logging to get detailed information about task execution:

```yaml
global:
  logging:
    level: debug
    structured: false
```

### Dry Run Mode

Use dry-run mode to see what actions would be taken without actually executing them:

```yaml
global:
  exec_mode: "dry-run"
```

For generated NemoClaw workspaces, keep dry-run commands provider/agent-specific:

```bash
DANTE_GLOBAL_BLOCKONEXIT=never \
DANTE_GLOBAL_EXECUTIONMODE=dry-run \
DANTE_TOFU_IACDIRECTORY="$(pwd)/iac" \
dante execute --workspace "$HOME/nemoclaw_workspace_csp" --config dante-vllm-nemoclaw.yaml --workflow deploy-nemoclaw-with-vllm
```

Generated NemoClaw provider configs also include Deep Code workflows. These
onboard `langchain-deepagents-code`, run `validate-nemo-deep-code`, and archive the
`nemo-deep-code/` artifacts without adding `validate-nemoclaw`, `agent-eval`,
or `aiperf` to the Deep Code path. Use the provider-specific NemoClaw config
for the runtime under test. Cleanup uses the matching
`destroy-nemo-deep-code-with-<provider>` workflow in the same config:

```bash
DANTE_GLOBAL_BLOCKONEXIT=never \
dante execute --workspace "$HOME/nemoclaw_workspace_spark1" --config dante-ollama-nemoclaw.yaml --workflow deploy-nemo-deep-code-with-ollama
```

### Explicit NICo development credentials

The Visualizer does not supply a default development client secret or
administrator password. Set `global.visualizer.nico_ui.development_auth.client_secret` and,
when bootstrapping development roles, `admin_password` explicitly in a private
workspace or through `NICO_DEV_CLIENT_SECRET` and `NICO_DEV_ADMIN_PASSWORD`.
Example YAML profiles retain empty credential slots. The DSX full-deploy and
NICo component generators populate the protected `.env` with the upstream public
lab defaults (`nico-local-secret` and `admin`) for missing or empty slots.
Existing nonempty workspace values win, then nonempty generator environment
values, then lab defaults. Customized deployments must supply their current
matching values; generation does not authenticate against Keycloak.

| Setting | Environment variable | Default | Purpose |
| --- | --- | --- | --- |
| `global.visualizer.nico_ui.development_auth.client_secret` | `NICO_DEV_CLIENT_SECRET` | Empty | Service-account credential required when development authentication is enabled. |
| `global.visualizer.nico_ui.development_auth.admin_password` | `NICO_DEV_ADMIN_PASSWORD` | Empty | Administrator credential required for development role bootstrap and administrator-backed actions. |

These settings are **consumer credentials**, not Keycloak provisioning inputs.
`deploy-nico-rest` runs the selected NICo checkout's
`helm-prereqs/keycloak/setup.sh`, whose `realm-configmap.yaml` seeds the realm on
initial import. In the validated NICo revision
`d7f1b5b675cbad7c7630389ea555d3e214b1ee1e`, the `ncx-service` realm client and
`helm/rest/nico-rest/charts/nico-rest-common/values.yaml` still declare the legacy
lab secret `nico-local-secret`. Existing Keycloak state is authoritative after
initialization. DANTE's `ConfigureDevelopmentAuth` grants organization roles to
the existing service account; it does not set or rotate its secret or the
administrator password.

Removing the Visualizer's fallback does not remove that upstream account or
change its secret. Supply the account's actual current value explicitly. An
empty value prevents development-auth startup; a nonmatching value causes token
requests to fail. Setting an arbitrary new value in `NICO_DEV_CLIENT_SECRET`
does not rotate Keycloak. Obtain credentials from the selected deployment or
its configured secret provider and pass them in the protected runner environment.
For generated Docker workspaces, populate the owner-only `.env` and use the
generated `--env-file` command. Generation retains nonempty credentials and
unrelated settings, fills missing/empty lab slots, and writes the file atomically
with mode `0600`. Automatic lab initialization is a workspace-generation feature;
the Visualizer runtime has no credential fallback.

Legacy imported NICo VM token/host-OS helpers and LaunchLayer credential seeding
still contain the upstream lab literal. This change does not remove all static
credentials throughout NICo or DANTE. Before rotating that lab account, reconcile
Keycloak, the REST common Secret, the Visualizer/validation clients, and any
LaunchLayer or imported helper consumers in the selected workflow. The full DSX
profile covers NICo, DPF, RMS, StratumSIM and modeled VMs; its successful test does
not establish compatibility for a separately deployed LaunchLayer after rotation.

Development token requests require a numeric loopback Keycloak target and do
not follow redirects. An SSH-forwarded loopback endpoint may still terminate
on a remote machine; the operator must ensure that target belongs to the
intended isolated development environment. Credentials and acquired bearer
tokens remain server-side and are registered for diagnostic redaction.
