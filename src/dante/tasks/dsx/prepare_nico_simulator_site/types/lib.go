// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package prepare_nico_simulator_site

import factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"

type Config struct {
	factorytypes.SiteRequest `yaml:",inline"`
	Skip                     *bool `yaml:"skip" default:"false" helptext:"Skip isolated simulator site preparation"`
}
type Result = factorytypes.SiteResult
