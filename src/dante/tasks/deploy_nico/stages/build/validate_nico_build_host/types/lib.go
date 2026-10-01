// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_build_host

type Config struct {
	Skip           *bool    `yaml:"skip" default:"false" helptext:"If true, skip NICo build-host validation"`
	SourcePath     string   `yaml:"source_path" path:"true" helptext:"Path to the unified NVIDIA infra-controller checkout"`
	MinimumDiskGB  int      `yaml:"minimum_disk_gb" default:"150" helptext:"Minimum free disk space required on the build filesystem"`
	RequireLinux   *bool    `yaml:"require_linux" default:"true" helptext:"Require a Linux build host"`
	Commands       []string `yaml:"commands" helptext:"Commands that must be available; defaults to git, make, docker, helm, helmfile, and python3"`
	InstallMissing *bool    `yaml:"install_missing" default:"true" helptext:"Install missing required commands (and docker buildx) on the build host instead of only failing validation"`
}

type Result struct {
	OperatingSystem string   `yaml:"operating_system"`
	Architecture    string   `yaml:"architecture"`
	FreeDiskGB      uint64   `yaml:"free_disk_gb"`
	Commands        []string `yaml:"commands"`
}
