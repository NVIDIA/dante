// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package prepare_nico_simulator_site

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
)

type Config struct {
	ChartRegistry            charttypes.Config `yaml:"chart_registry" helptext:"Published Helm chart cache for remote references; explicit local chart paths remain source overrides"`
	factorytypes.SiteRequest `yaml:",inline"`
	Skip                     *bool `yaml:"skip" default:"false" helptext:"Skip isolated simulator site preparation"`
}
type Result = factorytypes.SiteResult
