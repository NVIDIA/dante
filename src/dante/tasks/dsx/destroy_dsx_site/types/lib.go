// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import site "github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"

type Config struct {
	site.Site       `yaml:",inline"`
	Skip            *bool `yaml:"skip" default:"false" helptext:"Skip the dsx-site teardown"`
	Purge           *bool `yaml:"purge" default:"false" helptext:"Also delete the simulator's state under work_dir, including the artifact cache"`
	RemoveContainer *bool `yaml:"remove_container" default:"false" helptext:"Also remove the host container when host_container is enabled"`
}

type Result struct{}
