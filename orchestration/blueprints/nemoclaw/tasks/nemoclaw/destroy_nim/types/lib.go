// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nim

// Result captures the NIM cleanup details emitted after a successful destroy.
type Result struct {
	Hostname           string `yaml:"hostname"`
	User               string `yaml:"user"`
	ContainerName      string `yaml:"container_name"`
	CacheVolumeName    string `yaml:"cache_volume_name"`
	RemovedCacheVolume bool   `yaml:"removed_cache_volume"`
}

// Config contains the host-side NIM destroy controls for a NemoClaw target.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname     string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to clean up"`
	User         string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`
	SudoPassword string `yaml:"sudo_password" envalias:"NEMOCLAW_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password override for the NemoClaw host. If omitted, the task falls back to ssh.password"`

	StateDir        string `yaml:"state_dir" default:"~/.dante/nemoclaw" helptext:"Remote directory containing task-managed NIM container state"`
	ContainerName   string `yaml:"container_name" default:"nim" helptext:"Docker container name used for the NIM service"`
	CacheVolumeName string `yaml:"cache_volume_name" default:"nim-cache" helptext:"Docker volume mounted at the NIM cache path to persist model downloads"`

	RemoveCacheVolume *bool `yaml:"remove_cache_volume" default:"false" helptext:"If true, remove the Docker volume containing downloaded NIM model data"`
}
