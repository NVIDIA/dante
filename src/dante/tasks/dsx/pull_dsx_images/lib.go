// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package pull_dsx_images

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/pull_dsx_images/types"
)

const TaskName = "pull-dsx-images"
const Description = "Pulls published container images without a container build fallback"

type Task struct{ conf types.Config }

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	settings := conf.Tasks.PullDsxImages
	settings.ImageRegistry = settings.ImageRegistry.WithDefaults(conf.ImageRegistryDefaults())
	return Task{conf: settings}, nil
}
func (Task) GetName() string { return TaskName }
func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	r, e := imagecache.PullImages(t.conf)
	results.PullDsxImages = &r
	return results, e
}
