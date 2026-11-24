// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ncpdk_tools

import (
	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
)

// Config removes what install-ncpdk-tools recorded on the workflow's SSH
// target.
type Config struct {
	Skip *bool  `yaml:"skip" default:"false" helptext:"Skip the teardown"`
	Dir  string `yaml:"dir" default:"/var/lib/dante/ncpdk" helptext:"install-ncpdk-tools' dir; the task removes only what the record in it names"`
}

type Result = ncpdk_types.ToolsDestroyResult
