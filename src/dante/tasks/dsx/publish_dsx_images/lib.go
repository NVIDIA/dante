// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package publish_dsx_images

import (
	"context"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecatalog"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/publish_dsx_images/types"
)

const TaskName = "publish-dsx-images"
const Description = "Identifies DSX/NICo images, pulls published versions, and builds and publishes missing images without deploying workloads"

type Task struct{ conf types.Config }

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	settings := conf.Tasks.PublishDsxImages
	settings.ImageRegistry = settings.ImageRegistry.WithDefaults(conf.ImageRegistryDefaults())
	settings.ChartRegistry = settings.ChartRegistry.WithDefaults(conf.ChartRegistryDefaults())
	return Task{conf: settings}, nil
}
func (Task) GetName() string { return TaskName }
func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	result, err := imagecatalog.Publish(context.Background(), t.conf)
	results.PublishDsxImages = &result
	return results, err
}
