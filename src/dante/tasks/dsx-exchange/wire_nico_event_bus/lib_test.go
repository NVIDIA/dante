// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package wire_nico_event_bus

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	deploy_nico_core "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_core/types"
	deploy_nico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	types "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/wire_nico_event_bus/types"
	"gotest.tools/v3/assert"
)

func TestWireNicoEventBusSkip(t *testing.T) {
	skip := true
	task := Task{conf: types.Config{Skip: &skip}, workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.WireNicoEventBus == nil)
}

func TestWireNicoEventBusName(t *testing.T) {
	assert.Equal(t, Task{}.GetName(), TaskName)
}

// The chart comes from an explicit override first, then from deploy-nico-core's
// result, then from the checkout's conventional helm directory; with none of
// them the task refuses instead of guessing a path on the target host.
func TestWireNicoEventBusChartPath(t *testing.T) {
	task := Task{conf: types.Config{ChartPath: "/opt/nico/chart"}}
	chart, err := task.chartPath(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Equal(t, chart, "/opt/nico/chart")

	task = Task{}
	chart, err = task.chartPath(tasks.WorkflowResults{DeployNico: &deploy_nico.Result{DeployNicoCore: &deploy_nico_core.Result{ChartPath: "/home/nvidia/nico/checkout/helm"}}})
	assert.NilError(t, err)
	assert.Equal(t, chart, "/home/nvidia/nico/checkout/helm")

	task = Task{conf: types.Config{SourcePath: "/home/nvidia/nico/checkout"}}
	chart, err = task.chartPath(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Equal(t, chart, "/home/nvidia/nico/checkout/helm")

	_, err = Task{}.chartPath(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "source_path or chart_path")
}
