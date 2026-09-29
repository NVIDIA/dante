// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nemohermes

// Result records the host and deployment identifiers used for a NemoHermes
// destroy attempt.
type Result struct {
	Hostname       string `yaml:"hostname"`
	User           string `yaml:"user"`
	StateDir       string `yaml:"state_dir"`
	SandboxName    string `yaml:"sandbox_name"`
	DeploymentName string `yaml:"deployment_name"`
	Command        string `yaml:"command"`
	Metrics        string `yaml:"metrics"`
}

// Config contains the controls for cleaning up NemoHermes. By default,
// destroy-nemohermes reuses the destroy-nemoclaw cleanup flow because
// NemoHermes is installed as the Hermes agent variant of NemoClaw.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to clean up"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir       string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory used to find task-managed NemoHermes/NemoClaw state"`
	SandboxName    string `yaml:"sandbox_name" helptext:"Existing NemoClaw sandbox containing the NemoHermes deployment. If omitted, Dante uses a preceding deploy-nemohermes or deploy-nemoclaw result when available, otherwise nemoclaw"`
	DeploymentName string `yaml:"deployment_name" default:"nemohermes" helptext:"Logical NemoHermes deployment name recorded in task results"`
	PurgeCache     *bool  `yaml:"purge_cache" default:"false" helptext:"Purge NemoClaw images, checkout and installer downloads when using the default cleanup; unavailable with destroy_command"`
	DestroyCommand string `yaml:"destroy_command" helptext:"Optional shell command executed on the remote host instead of the default NemoClaw destroy flow. The command can reference SANDBOX_NAME, NEMOHERMES_DEPLOYMENT_NAME, and STATE_DIR"`
}
