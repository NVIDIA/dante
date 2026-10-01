// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nemoclaw

// Result captures the Dante post-install validation outputs for a NemoClaw
// sandbox. A successful deploy-nemoclaw can be followed by this task to debug
// Dante's validation gates independently from the raw upstream installer.
type Result struct {
	Hostname           string `yaml:"hostname"`
	User               string `yaml:"user"`
	StateDir           string `yaml:"state_dir"`
	SandboxName        string `yaml:"sandbox_name"`
	AgentName          string `yaml:"agent_name"`
	DashboardURL       string `yaml:"dashboard_url"`
	OpenClawAPIBaseURL string `yaml:"openclaw_api_base_url"`
	Metrics            string `yaml:"metrics"`
}

// Config contains the Dante-owned post-install validation controls for a
// NemoClaw sandbox.
type Config struct {
	RebootBeforeValidation *bool `yaml:"reboot_before_validation" default:"false" helptext:"Explicit disruptive test: reboot the target and require automatic boot recovery before any validation repair"`
	RebootTimeoutSeconds   int   `yaml:"reboot_timeout_seconds" default:"1800" helptext:"Maximum seconds to wait for a changed host boot ID and successful DANTE boot recovery"`
	Skip                   *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to validate"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir                 string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory where deploy-nemoclaw wrote deploy.env and where validation metrics are stored"`
	SandboxName              string `yaml:"sandbox_name" default:"my-assistant" helptext:"NemoClaw/OpenShell sandbox name to validate"`
	AgentName                string `yaml:"agent_name" default:"auto" helptext:"Agent runtime to validate. Use auto to infer from deploy-nemohermes results or deploy.env; supported values are openclaw and hermes"`
	DashboardPort            int    `yaml:"dashboard_port" default:"0" helptext:"Optional OpenClaw dashboard port override. Hermes validation uses hermes_dashboard_port instead. When unset, validate-nemoclaw reads DASHBOARD_PORT from deploy.env and falls back to 18789"`
	HermesAPIPort            int    `yaml:"hermes_api_port" default:"8642" helptext:"VM-local OpenShell forward port where the NemoHermes API exposes /v1 during Hermes validation"`
	HermesDashboardPort      int    `yaml:"hermes_dashboard_port" default:"9119" helptext:"VM-local OpenShell forward port where the native NemoHermes dashboard is probed as a non-fatal diagnostic during Hermes validation"`
	ValidationTimeoutSeconds int    `yaml:"validation_timeout_seconds" default:"300" helptext:"Maximum seconds per sandbox/dashboard readiness wait and per OpenClaw chat completion request during Dante validation"`
	NemoclawCredentialsFile  string `yaml:"nemoclaw_credentials_file" path:"true" helptext:"Optional path to the same workspace-local env file used by deploy-nemoclaw. When set, validate-nemoclaw checks that those credential keys exist in the NemoClaw and OpenClaw credential stores"`

	PublicDashboardForward *bool `yaml:"public_dashboard_forward,omitempty" default:"false" helptext:"OpenClaw-only. If true, validate and leave a public OpenClaw dashboard forward on 0.0.0.0:<dashboard-port>. If false, the task uses a VM-local forward on 127.0.0.1:<dashboard-port>"`
	KeepDashboardForward   *bool `yaml:"keep_dashboard_forward,omitempty" default:"false" helptext:"OpenClaw-only. If true, leave the VM-local dashboard forward running after successful validation so a DANTE-owned SSH tunnel and Visualizer proxy can reach OpenClaw without exposing the dashboard publicly"`
}
