// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_nico_vm_runtime

import tasktypes "github.com/nvidia/dante/src/dante/tasks/dsx/build_nico_vm_runtime/types"

// Config enables the existing standalone operation inside deploy-nico.
type Config struct {
	Enabled          *bool `yaml:"enabled" default:"false" helptext:"Run this optional stage inside deploy-nico"`
	tasktypes.Config `yaml:",inline"`
}
type Result = tasktypes.Result
