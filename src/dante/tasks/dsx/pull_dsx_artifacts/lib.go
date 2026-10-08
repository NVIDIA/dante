// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package pull_dsx_artifacts

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/ocicopy"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/pull_dsx_artifacts/types"
)

const TaskName = "pull-dsx-artifacts"
const Description = "Copies published OCI containers and charts by digest without building"

type Task struct{ conf types.Config }

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	c := conf.Tasks.PullDsxArtifacts
	c.ImageRegistry = c.ImageRegistry.WithDefaults(conf.ImageRegistryDefaults())
	return Task{conf: c}, nil
}
func (Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	out, err := ocicopy.Pull(t.conf)
	r.PullDsxArtifacts = &out
	return r, err
}
