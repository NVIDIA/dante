// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package enable_vmaas_dh_services

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer"
	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	"github.com/nvidia/dante/src/dante/tasks"
	dh "github.com/nvidia/dante/src/dante/tasks/launch-layer/deploy_launch_layer_dh/types"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/enable_vmaas_dh_services/types"
	"gotest.tools/v3/assert"
)

func TestEnableVmaasDhServicesSkip(t *testing.T) {
	skip := true
	result, err := Task{conf: types.Config{Skip: &skip}}.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.EnableVmaasDhServices == nil)
}

// The VMaaS upgrade must land on the chart deploy-launch-layer-dh installed,
// never silently fall back to the default while the release is pinned
// elsewhere: explicit override, then launch_layer_version, then the DH
// task's result from the same run, then the default.
func TestEnableVmaasDhServicesFollowsTheDHChart(t *testing.T) {
	none := tasks.WorkflowResults{}
	ref, version := launchlayer.ResolveChart(Task{}.chartSelection(none))
	assert.Equal(t, ref, launchlayer.DefaultChartRef)
	assert.Equal(t, version, launchlayer.DefaultVersion)

	fromDH := tasks.WorkflowResults{DeployLaunchLayerDh: &dh.Result{Done: true, ChartRef: launchlayer.DefaultChartRef, Version: "v1.1.35"}}
	ref, version = launchlayer.ResolveChart(Task{}.chartSelection(fromDH))
	assert.Equal(t, ref, launchlayer.DefaultChartRef)
	assert.Equal(t, version, "v1.1.35")

	fromDHLocal := tasks.WorkflowResults{DeployLaunchLayerDh: &dh.Result{Done: true, ChartRef: "/home/nvidia/ll/chart", Version: "v1.1.35"}}
	ref, version = launchlayer.ResolveChart(Task{}.chartSelection(fromDHLocal))
	assert.Equal(t, ref, "/home/nvidia/ll/chart")
	assert.Equal(t, version, "v1.1.35")

	setting := Task{conf: types.Config{LaunchLayerVersion: "v1.1.36"}}
	_, version = launchlayer.ResolveChart(setting.chartSelection(fromDH))
	assert.Equal(t, version, "v1.1.36")

	explicit := Task{conf: types.Config{LaunchLayerVersion: "v1.1.36", Chart: nico_types.HelmReleaseOverride{Version: "v1.1.37"}}}
	_, version = launchlayer.ResolveChart(explicit.chartSelection(fromDH))
	assert.Equal(t, version, "v1.1.37")
}
