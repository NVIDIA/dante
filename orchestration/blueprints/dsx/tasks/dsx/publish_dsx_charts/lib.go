// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package publish_dsx_charts

import (
	"context"
	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcatalog"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/publish_dsx_charts/types"
)

const TaskName = "publish-dsx-charts"
const Description = "Identifies and publishes pristine DSX/NICo Helm charts and their dependencies while preserving existing versions"

type Task struct{ conf types.Config }

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	settings := conf.Tasks.PublishDsxCharts
	settings.ChartRegistry = settings.ChartRegistry.WithDefaults(conf.ChartRegistryDefaults())
	return Task{conf: settings}, nil
}
func (Task) GetName() string { return TaskName }
func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	result, err := chartcatalog.Publish(context.Background(), t.conf)
	results.PublishDsxCharts = &result
	return results, err
}
