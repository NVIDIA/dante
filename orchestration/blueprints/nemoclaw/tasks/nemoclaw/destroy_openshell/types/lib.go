// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_openshell

// Result captures which OpenShell binary locations were removed from the
// NemoClaw host.
type Result struct {
	Hostname            string `yaml:"hostname"`
	User                string `yaml:"user"`
	RemovedUserBinary   bool   `yaml:"removed_user_binary"`
	RemovedSystemBinary bool   `yaml:"removed_system_binary"`
	RemovedRootBinary   bool   `yaml:"removed_root_binary"`
	Metrics             string `yaml:"metrics"`
}

// Config contains the host-side OpenShell cleanup controls for a NemoClaw
// target. It removes only the binaries that deploy-openshell owns.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to clean up"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory used to store task-managed OpenShell cleanup metrics"`

	RemoveUserBinary   *bool `yaml:"remove_user_binary" default:"true" helptext:"If true, remove ~/.local/bin/openshell for the SSH user"`
	RemoveSystemBinary *bool `yaml:"remove_system_binary" default:"true" helptext:"If true, remove /usr/local/bin/openshell"`
	RemoveRootBinary   *bool `yaml:"remove_root_binary" default:"true" helptext:"If true, remove /root/.local/bin/openshell"`
}
