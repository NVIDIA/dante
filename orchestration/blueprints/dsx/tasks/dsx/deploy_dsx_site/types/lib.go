// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import site "github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"

type Config struct {
	site.Site `yaml:",inline"`
	Skip      *bool    `yaml:"skip" default:"false" helptext:"Skip the dsx-site bring-up"`
	Stages    []string `yaml:"stages" helptext:"Stages to run, in order; empty runs every stage. Completed stages are skipped on a later run."`
}

type Result struct {
	AssetsSHA256 string   `yaml:"assets_sha256"`
	Stages       []string `yaml:"stages"`
	// The simulator the task deployed: its work_dir, and the host container's name when the container is enabled.
	WorkDir       string `yaml:"work_dir"`
	HostContainer string `yaml:"host_container"`
}
