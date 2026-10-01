// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nemohermes

// Result captures the host and deployment identifiers emitted after a
// NemoHermes deploy attempt succeeds.
type Result struct {
	Hostname       string `yaml:"hostname"`
	User           string `yaml:"user"`
	StateDir       string `yaml:"state_dir"`
	SandboxName    string `yaml:"sandbox_name"`
	DeploymentName string `yaml:"deployment_name"`
	Command        string `yaml:"command"`
	Metrics        string `yaml:"metrics"`
}

// Config contains the controls for deploying NemoHermes on an SSH-reachable
// host.
type Config struct {
	BootRecovery *bool `yaml:"boot_recovery" default:"true" helptext:"Enable DANTE systemd boot recovery using the native NemoClaw sandbox start command; requires Linux systemd"`
	Skip         *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to configure"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	RepoURL                 string `yaml:"repo_url" default:"https://github.com/NVIDIA/NemoClaw.git" helptext:"Git URL used to clone NemoClaw onto the remote host before onboarding the Hermes agent"`
	NemoclawRepoRef         string `yaml:"nemoclaw_repo_ref" default:"main" helptext:"Git branch, tag, or commit to checkout after cloning NemoClaw"`
	NemoclawCredentialsFile string `yaml:"nemoclaw_credentials_file" path:"true" helptext:"Optional path to a workspace-local env file containing provider credentials that Dante writes to both ~/.nemoclaw/credentials.json and ~/.openclaw/credentials.json on the remote host before install.sh runs"`

	InstallDir     string `yaml:"install_dir" default:"/var/lib/dante/nemoclaw" helptext:"Remote directory where the NemoClaw repository is cloned. Dante refreshes tracked source on each deploy while preserving installed build artifacts until upstream rebuilds them"`
	StateDir       string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory used to store task-managed NemoHermes state and metrics"`
	SandboxName    string `yaml:"sandbox_name" helptext:"NemoHermes/NemoClaw sandbox name. If omitted, Dante uses a preceding deploy-nemoclaw result when available, otherwise nemoclaw"`
	DeploymentName string `yaml:"deployment_name" default:"nemohermes" helptext:"Logical NemoHermes deployment name passed to the default CLI forms"`
	ConfigPath     string `yaml:"config_path" helptext:"Optional remote NemoHermes configuration path passed to the default CLI forms as --config"`
	DeployCommand  string `yaml:"deploy_command" helptext:"Optional shell command executed on the remote host to deploy NemoHermes. The command can reference SANDBOX_NAME, NEMOHERMES_DEPLOYMENT_NAME, NEMOHERMES_CONFIG_PATH, and STATE_DIR"`

	SandboxGPU            *bool  `yaml:"sandbox_gpu,omitempty" default:"true" helptext:"If false, pass NEMOCLAW_SANDBOX_GPU=0 to force CPU sandbox behavior during NemoHermes onboarding. True leaves upstream sandbox GPU auto-detection enabled"`
	PolicyAnswer          string `yaml:"policy_answer" default:"" helptext:"Answer fed to the final policy-preset prompt during NemoHermes onboarding. Leave empty to accept the default suggested presets"`
	PolicyPresets         string `yaml:"policy_presets" default:"local-inference,npm,pypi,brew,github,huggingface,brave,weather,public-reference,slack,discord,telegram,wechat,whatsapp,jira,outlook,openclaw-pricing,openclaw-diagnostics-otel-local" helptext:"Comma-separated NemoClaw policy presets passed as NEMOCLAW_POLICY_PRESETS during non-interactive onboarding. Set policy_answer to skip to disable policy preset application"`
	InstallTimeoutSeconds int    `yaml:"install_timeout_seconds" default:"1200" helptext:"Maximum number of seconds to wait for the upstream NemoClaw install.sh flow before terminating it"`
	OnboardSessionMode    string `yaml:"onboard_session_mode" default:"auto" helptext:"How to handle a previous NemoHermes onboarding session before running install.sh. Options: auto, fresh, resume, none"`

	InferenceProvider      string `yaml:"inference_provider" default:"nvidia" envalias:"NEMOCLAW_PROVIDER" helptext:"Inference provider used for NemoHermes onboarding. Supported values match deploy-nemoclaw: auto, nvidia, ollama, vllm, native-vllm, custom, routed, nim, and install-vllm"`
	InferenceModel         string `yaml:"inference_model" default:"" envalias:"NEMOCLAW_MODEL" helptext:"Model ID or tag passed to NemoHermes as NEMOCLAW_MODEL for the selected inference provider"`
	InferenceEndpointURL   string `yaml:"inference_endpoint_url" default:"" envalias:"NEMOCLAW_ENDPOINT_URL" helptext:"Endpoint URL passed to NemoHermes as NEMOCLAW_ENDPOINT_URL. Required for custom providers and optional for local runtimes. Leave empty after deploy-ollama, deploy-vllm, or deploy-nim so Dante can select the sandbox-facing host endpoint"`
	InferencePreferredAPI  string `yaml:"inference_preferred_api" default:"" envalias:"NEMOCLAW_PREFERRED_API" helptext:"Optional NEMOCLAW_PREFERRED_API value for compatible endpoints, such as openai-completions or openai-responses"`
	CompatibleAPIKey       string `yaml:"compatible_api_key" default:"dummy" envalias:"COMPATIBLE_API_KEY" secret:"true" helptext:"API key passed to NemoHermes as COMPATIBLE_API_KEY for custom OpenAI-compatible endpoints. Use dummy for unauthenticated local endpoints"`
	OllamaRequireTools     *bool  `yaml:"ollama_require_tools,omitempty" default:"true" helptext:"If false with inference_provider=ollama, pass NEMOCLAW_OLLAMA_REQUIRE_TOOLS=0 so NemoClaw can onboard Ollama models that pass chat completions but do not satisfy the strict structured tool-call probe"`
	InferenceProxyEnabled  *bool  `yaml:"inference_proxy_enabled,omitempty" default:"true" helptext:"If true, loopback-bound local vLLM and NIM deploy results can still be exposed to the OpenShell sandbox through a Dante-managed VM-local TCP proxy. Wildcard-bound local runtimes use the direct host endpoint instead"`
	InferenceProxyHost     string `yaml:"inference_proxy_host" default:"host.openshell.internal" helptext:"Host name used inside OpenShell for direct local inference endpoints and Dante-managed local inference proxy endpoints"`
	InferenceProxyBindHost string `yaml:"inference_proxy_bind_host" default:"0.0.0.0" helptext:"Host interface where the VM-local inference proxy listens when a loopback-bound runtime requires proxying"`
	InferenceProxyPort     int    `yaml:"inference_proxy_port" default:"0" helptext:"Optional fixed port for the Dante-managed local inference proxy. When unset, Dante uses the runtime port plus 10000"`

	PublicDashboardForward *bool `yaml:"public_dashboard_forward,omitempty" default:"false" helptext:"If true, pass the host dashboard origin into the NemoHermes installer and record a public dashboard URL for validate-nemoclaw"`
	HermesDashboardEnabled *bool `yaml:"hermes_dashboard_enabled,omitempty" default:"true" helptext:"If true, set NEMOCLAW_HERMES_DASHBOARD=1 before NemoHermes onboarding so NemoClaw builds and forwards the native Hermes dashboard"`
	HermesDashboardPort    int   `yaml:"hermes_dashboard_port" default:"9119" helptext:"Port passed to NemoClaw as NEMOCLAW_HERMES_DASHBOARD_PORT when enabling the native Hermes dashboard"`
	HermesDashboardTUI     *bool `yaml:"hermes_dashboard_tui,omitempty" default:"false" helptext:"If true, set NEMOCLAW_HERMES_DASHBOARD_TUI=1 before NemoHermes onboarding"`

	NVIDIAAPIKey string `yaml:"-" envconfig:"nvidia_api_key" envalias:"NVIDIA_API_KEY" helptext:"NVIDIA API key loaded from the environment and passed to the upstream installer for non-interactive NVIDIA Endpoints onboarding" secret:"true"`
}
