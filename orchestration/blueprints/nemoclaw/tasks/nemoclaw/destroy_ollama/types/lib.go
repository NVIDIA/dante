// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ollama

// Result records the host-side Ollama cleanup actions requested by the task.
type Result struct {
	Hostname      string `yaml:"hostname"`
	User          string `yaml:"user"`
	ContainerName string `yaml:"container_name"`
	VolumeName    string `yaml:"volume_name"`
	RemovedVolume bool   `yaml:"removed_volume"`
}

// Config contains the host-side Ollama destroy controls for a NemoClaw target.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to clean up"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory containing task-managed Ollama deploy state and logs"`

	ContainerName string `yaml:"container_name" default:"ollama" helptext:"Docker container name used for the Ollama service"`
	VolumeName    string `yaml:"volume_name" default:"ollama" helptext:"Docker volume mounted at /root/.ollama to persist pulled models"`

	RemoveVolume *bool `yaml:"remove_volume" default:"false" helptext:"If true, remove the Docker volume containing downloaded Ollama models"`
}
