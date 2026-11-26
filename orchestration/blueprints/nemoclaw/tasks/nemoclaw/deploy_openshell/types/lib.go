// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_openshell

// Result captures the OpenShell binary locations installed on the NemoClaw
// host so later tasks can rely on the expected user, system, and root paths.
type Result struct {
	Hostname             string `yaml:"hostname"`
	User                 string `yaml:"user"`
	OpenShellVersion     string `yaml:"openshell_version"`
	InstalledVersion     string `yaml:"installed_version"`
	InstalledRootVersion string `yaml:"installed_root_version"`
	UserPath             string `yaml:"user_path"`
	SystemPath           string `yaml:"system_path"`
	RootPath             string `yaml:"root_path"`
	Metrics              string `yaml:"metrics"`
}

// Config contains the host-side OpenShell release install controls for a
// NemoClaw target.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to configure"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir         string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory used to store task-managed OpenShell install state and metrics"`
	OpenShellVersion string `yaml:"openshell_version" default:"v0.0.39" helptext:"OpenShell release tag to install into ~/.local/bin/openshell, /usr/local/bin/openshell, and /root/.local/bin/openshell so NemoClaw can find the requested version"`
}
