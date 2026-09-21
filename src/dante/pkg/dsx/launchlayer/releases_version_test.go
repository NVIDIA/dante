// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"testing"

	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	"gotest.tools/v3/assert"
)

// One setting selects the LaunchLayer version for every release; an explicit
// chart override still wins, and nothing set means the pinned default.
func TestChartSelectionPrecedence(t *testing.T) {
	ref, version := ResolveChart(ChartSelection("", nico_types.HelmReleaseOverride{}))
	assert.Equal(t, ref, DefaultChartRef)
	assert.Equal(t, version, DefaultVersion)

	ref, version = ResolveChart(ChartSelection(" v1.1.35 ", nico_types.HelmReleaseOverride{}))
	assert.Equal(t, ref, DefaultChartRef)
	assert.Equal(t, version, "v1.1.35")

	ref, version = ResolveChart(ChartSelection("v1.1.35", nico_types.HelmReleaseOverride{Version: "v1.1.36"}))
	assert.Equal(t, ref, DefaultChartRef)
	assert.Equal(t, version, "v1.1.36")

	ref, version = ResolveChart(ChartSelection("v1.1.35", nico_types.HelmReleaseOverride{Ref: "/home/nvidia/ll/chart"}))
	assert.Equal(t, ref, "/home/nvidia/ll/chart")
	assert.Equal(t, version, "")
}
