// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nemoclaw

// Result captures the stable host and sandbox identifiers emitted after a
// successful deploy so later tasks do not need to parse transient SSH logs.
type Result struct {
	Hostname        string `yaml:"hostname"`
	User            string `yaml:"user"`
	InstallDir      string `yaml:"install_dir"`
	StateDir        string `yaml:"state_dir"`
	SandboxName     string `yaml:"sandbox_name"`
	NemoclawRepoRef string `yaml:"nemoclaw_repo_ref"`
	DashboardURL    string `yaml:"dashboard_url"`
	Metrics         string `yaml:"metrics"`
}

// Config contains the knobs for installing NemoClaw on an SSH-reachable host.
// Most host connection fields intentionally mirror the top-level SSH config so
// the task can inherit sane defaults without duplicating them in every
// workspace file.
type Config struct {
	BootRecovery *bool `yaml:"boot_recovery" default:"true" helptext:"Enable DANTE systemd boot recovery using the native NemoClaw sandbox start command; requires Linux systemd"`
	Skip         *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to configure"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	RepoURL                 string `yaml:"repo_url" default:"https://github.com/NVIDIA/NemoClaw.git" helptext:"Git URL used to clone NemoClaw onto the remote host"`
	NemoclawRepoRef         string `yaml:"nemoclaw_repo_ref" default:"main" helptext:"Git branch, tag, or commit to checkout after cloning NemoClaw"`
	NemoclawCredentialsFile string `yaml:"nemoclaw_credentials_file" path:"true" helptext:"Optional path to a workspace-local env file containing provider credentials that Dante writes to both ~/.nemoclaw/credentials.json and ~/.openclaw/credentials.json on the remote host before install.sh runs"`

	InstallDir string `yaml:"install_dir" default:"/var/lib/dante/nemoclaw" helptext:"Remote directory where the NemoClaw repository is cloned. Dante refreshes tracked source on each deploy while preserving installed build artifacts until upstream rebuilds them"`
	StateDir   string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory used to store task-managed backup files and cleanup markers"`

	SandboxName           string `yaml:"sandbox_name" default:"my-assistant" helptext:"Sandbox name supplied to nemoclaw onboard"`
	SandboxGPU            *bool  `yaml:"sandbox_gpu,omitempty" default:"true" helptext:"If false, pass NEMOCLAW_SANDBOX_GPU=0 to force CPU sandbox behavior during NemoClaw onboarding. True leaves upstream sandbox GPU auto-detection enabled"`
	PolicyAnswer          string `yaml:"policy_answer" default:"" helptext:"Answer fed to the final policy-preset prompt during nemoclaw onboard. Leave empty to accept the default suggested presets"`
	PolicyPresets         string `yaml:"policy_presets" default:"local-inference,npm,pypi,brew,github,huggingface,brave,weather,public-reference,slack,discord,telegram,wechat,whatsapp,jira,outlook,openclaw-pricing,openclaw-diagnostics-otel-local" helptext:"Comma-separated NemoClaw policy presets passed as NEMOCLAW_POLICY_PRESETS during non-interactive onboarding. Set policy_answer to skip to disable policy preset application"`
	InstallTimeoutSeconds int    `yaml:"install_timeout_seconds" default:"1200" helptext:"Maximum number of seconds to wait for the upstream NemoClaw install.sh flow before terminating it"`
	OnboardSessionMode    string `yaml:"onboard_session_mode" default:"auto" helptext:"How to handle a previous NemoClaw onboarding session before running install.sh. Options: auto, fresh, resume, none. Auto discards recorded sessions with --fresh so deploy converges from stale or failed onboarding state"`
	ConnectRetries        int    `yaml:"connect_retries" default:"2" helptext:"Number of extra attempts to reconnect over SSH and re-run the install flow when the connection drops mid-run (for example when an SSM tunnel restarts during a long sandbox build). Retries resume the recorded onboarding session and reuse the remote Docker layer cache, so they converge quickly. Set to 0 to disable reconnect-and-resume"`

	InferenceProvider      string `yaml:"inference_provider" default:"nvidia" envalias:"NEMOCLAW_PROVIDER" helptext:"Inference provider used for NemoClaw onboarding. Supported values are auto, nvidia, ollama, vllm, native-vllm, custom, routed, nim, and install-vllm. Auto infers ollama, vllm, or nim from the runtime deploy task that appears before deploy-nemoclaw in the selected workflow. vllm maps to NemoClaw's local vLLM provider when inference_endpoint_url is empty; native-vllm is a compatibility alias; use custom for explicit OpenAI-compatible endpoints"`
	InferenceModel         string `yaml:"inference_model" default:"" envalias:"NEMOCLAW_MODEL" helptext:"Model ID or tag passed to NemoClaw as NEMOCLAW_MODEL for the selected inference provider"`
	InferenceEndpointURL   string `yaml:"inference_endpoint_url" default:"" envalias:"NEMOCLAW_ENDPOINT_URL" helptext:"Endpoint URL passed to NemoClaw as NEMOCLAW_ENDPOINT_URL. Required for custom providers and optional for local runtimes. Leave empty after deploy-ollama, deploy-vllm, or deploy-nim so Dante can select the sandbox-facing host endpoint"`
	InferencePreferredAPI  string `yaml:"inference_preferred_api" default:"" envalias:"NEMOCLAW_PREFERRED_API" helptext:"Optional NEMOCLAW_PREFERRED_API value for compatible endpoints, such as openai-completions or openai-responses. Dante defaults vllm/custom to openai-completions when omitted"`
	CompatibleAPIKey       string `yaml:"compatible_api_key" default:"dummy" envalias:"COMPATIBLE_API_KEY" secret:"true" helptext:"API key passed to NemoClaw as COMPATIBLE_API_KEY for custom OpenAI-compatible endpoints. Use dummy for unauthenticated local endpoints"`
	OllamaRequireTools     *bool  `yaml:"ollama_require_tools,omitempty" default:"true" helptext:"If false with inference_provider=ollama, pass NEMOCLAW_OLLAMA_REQUIRE_TOOLS=0 so NemoClaw can onboard Ollama models that pass chat completions but do not satisfy the strict structured tool-call probe"`
	InferenceProxyEnabled  *bool  `yaml:"inference_proxy_enabled,omitempty" default:"true" helptext:"If true, loopback-bound local vLLM and NIM deploy results can still be exposed to the OpenShell sandbox through a Dante-managed VM-local TCP proxy. Wildcard-bound local runtimes use the direct host endpoint instead"`
	InferenceProxyHost     string `yaml:"inference_proxy_host" default:"host.openshell.internal" helptext:"Host name used inside OpenShell for direct local inference endpoints and Dante-managed local inference proxy endpoints"`
	InferenceProxyBindHost string `yaml:"inference_proxy_bind_host" default:"0.0.0.0" helptext:"Host interface where the VM-local inference proxy listens when a loopback-bound runtime requires proxying"`
	InferenceProxyPort     int    `yaml:"inference_proxy_port" default:"0" helptext:"Optional fixed port for the Dante-managed local inference proxy. When unset, Dante uses the runtime port plus 10000"`

	PublicDashboardForward *bool `yaml:"public_dashboard_forward,omitempty" default:"false" helptext:"If true, pass the host dashboard origin into the NemoClaw installer and record a public dashboard URL for validate-nemoclaw. validate-nemoclaw owns creating and checking any persistent dashboard forward"`

	OpenClawOTELEnabled                   *bool    `yaml:"openclaw_otel_enabled,omitempty" default:"true" helptext:"If true, start the host-side OTEL collector and pass NEMOCLAW_OPENCLAW_OTEL=1 to NemoClaw onboarding so OpenClaw emits diagnostics-otel traces"`
	OpenClawOTELEndpoint                  string   `yaml:"openclaw_otel_endpoint" default:"http://host.openshell.internal:4318" helptext:"OTLP/HTTP endpoint passed as NEMOCLAW_OPENCLAW_OTEL_ENDPOINT. Use host.openshell.internal so the OpenShell sandbox reaches the host-side collector started by this task"`
	OpenClawOTELServiceName               string   `yaml:"openclaw_otel_service_name" default:"openclaw-gateway" helptext:"Service name passed as NEMOCLAW_OPENCLAW_OTEL_SERVICE_NAME for OpenClaw diagnostics traces"`
	OpenClawOTELSampleRate                *float64 `yaml:"openclaw_otel_sample_rate" default:"1.0" helptext:"Trace sample rate passed as NEMOCLAW_OPENCLAW_OTEL_SAMPLE_RATE. Use 1.0 for benchmark diagnostics"`
	OpenClawOTELCollectorOutputDir        string   `yaml:"openclaw_otel_output_dir" default:"~/.dante/nemoclaw/otel" helptext:"Remote directory mounted into the task-managed OTEL collector and archived by archive-nemoclaw-run"`
	OpenClawOTELCollectorImage            string   `yaml:"openclaw_otel_collector_image" default:"otel/opentelemetry-collector-contrib@sha256:125bdbeb7590cc1952c5b3430ecf14063568980c2c93d5b38676cc0446ed8108" helptext:"OpenTelemetry Collector Contrib container image used for the file exporter"`
	OpenClawOTELCollectorContainerName    string   `yaml:"openclaw_otel_collector_container_name" default:"openclaw-otel-collector" helptext:"Docker container name used for the task-managed OpenClaw OTEL collector"`
	OpenClawOTELCollectorListenHost       string   `yaml:"openclaw_otel_listen_host" default:"0.0.0.0" helptext:"Host interface where the OTLP/HTTP collector is published. Use 0.0.0.0 so OpenShell host.openshell.internal can reach it"`
	OpenClawOTELCollectorListenPort       int      `yaml:"openclaw_otel_listen_port" default:"4318" helptext:"Host TCP port published to the OTLP/HTTP receiver inside the collector"`
	OpenClawOTELTracesFile                string   `yaml:"openclaw_otel_traces_file" default:"openclaw-traces.jsonl" helptext:"File name under openclaw_otel_output_dir where the collector writes OpenClaw OTLP trace exports"`
	OpenClawOTELCollectorPullImage        *bool    `yaml:"openclaw_otel_pull_image,omitempty" default:"true" helptext:"If true, pull the configured OTEL collector image before starting the container"`
	OpenClawCLIAdminPolicy                string   `yaml:"openclaw_cli_admin_policy" default:"manual" helptext:"OpenClaw CLI admin policy: manual waits for operator approval; managed-local-cli authorizes native operator.admin approval only for the verified sandbox primary CLI identity and public key. Browser and unrelated device requests remain unapproved"`
	OpenClawRestartApprovalTimeoutSeconds *int     `yaml:"openclaw_restart_approval_timeout_seconds" default:"300" helptext:"Seconds to wait when native OpenClaw restart reports scope upgrade pending approval; 0 disables waiting, maximum 300. Automatic approval requires openclaw_cli_admin_policy=managed-local-cli"`
	OpenClawProviderTimeoutSeconds        int      `yaml:"openclaw_provider_timeout_seconds" default:"300" helptext:"Timeout in seconds written to OpenClaw's generated inference provider config after install. Increase for slow local or self-hosted providers"`
	OpenClawContextWindow                 int      `yaml:"openclaw_context_window" default:"0" helptext:"Effective context limit in tokens for the OpenClaw inference model. Match the serving runtime limit so compaction runs before context overflow. Zero preserves the installed model setting"`

	AgentName              string `yaml:"agent_name" default:"openclaw" helptext:"Agent runtime to onboard through the NemoClaw installer. Leave empty or use openclaw for the default OpenClaw agent; use hermes for NemoHermes"`
	HermesDashboardEnabled *bool  `yaml:"hermes_dashboard_enabled,omitempty" default:"false" helptext:"If true with agent_name=hermes, set NEMOCLAW_HERMES_DASHBOARD=1 before onboarding so NemoClaw builds and forwards the native Hermes dashboard"`
	HermesDashboardPort    int    `yaml:"hermes_dashboard_port" default:"9119" helptext:"Port passed to NemoClaw as NEMOCLAW_HERMES_DASHBOARD_PORT when enabling the native Hermes dashboard"`
	HermesDashboardTUI     *bool  `yaml:"hermes_dashboard_tui,omitempty" default:"false" helptext:"If true with agent_name=hermes, set NEMOCLAW_HERMES_DASHBOARD_TUI=1 before onboarding"`

	NVIDIAAPIKey string `yaml:"-" envconfig:"nvidia_api_key" envalias:"NVIDIA_API_KEY" helptext:"NVIDIA API key loaded from the environment and passed to the upstream installer for non-interactive NVIDIA Endpoints onboarding" secret:"true"`
}
