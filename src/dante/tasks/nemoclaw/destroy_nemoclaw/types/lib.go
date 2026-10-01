// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nemoclaw

// Result records which host-side cleanup actions were requested so workflow
// outputs can summarize what destroy attempted to remove or restore.
type Result struct {
	Hostname             string `yaml:"hostname"`
	InstallDir           string `yaml:"install_dir"`
	StateDir             string `yaml:"state_dir"`
	SandboxName          string `yaml:"sandbox_name"`
	RemovedInstallDir    bool   `yaml:"removed_install_dir"`
	RestoredDockerDaemon bool   `yaml:"restored_docker_daemon"`
}

// Config contains the cleanup controls for a prior deploy-nemoclaw run. The
// toggles are intentionally narrow so operators can keep the host clone or
// docker membership when they are debugging locally.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to clean up"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	InstallDir string `yaml:"install_dir" default:"/var/lib/dante/nemoclaw" helptext:"Remote NemoClaw clone directory to remove during cleanup. This matches deploy-nemoclaw's persistent checkout path"`
	StateDir   string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory containing task-managed backup files and cleanup markers"`

	SandboxName   string `yaml:"sandbox_name" default:"my-assistant" helptext:"Sandbox name to destroy before removing host-side NemoClaw artifacts"`
	DashboardPort int    `yaml:"dashboard_port" default:"0" helptext:"Optional OpenClaw dashboard port to clean up. When unset, destroy-nemoclaw reads validate.env or deploy.env and falls back to 18789"`

	RemoveInstallDir             *bool `yaml:"remove_install_dir" default:"false" helptext:"If true, remove the cloned NemoClaw repository from the remote host"`
	RemoveRelatedDockerArtifacts *bool `yaml:"remove_related_docker_artifacts" default:"true" helptext:"If true, remove Docker containers, volumes and networks whose names match nemoclaw, openclaw, or openshell"`
	RemoveDockerImages           *bool `yaml:"remove_docker_images" default:"false" helptext:"Remove related images as well as runtime artifacts; normal destroy preserves images"`
	PurgeCache                   *bool `yaml:"purge_cache" default:"false" helptext:"Remove the checkout, dedicated installer download cache and related images in addition to deployment state; does not prune shared BuildKit or provider model caches"`
	RemoveDockerGroupMembership  *bool `yaml:"remove_docker_group_membership" default:"false" helptext:"If true, remove the target user from the docker group when deploy-nemoclaw added that membership"`
}
