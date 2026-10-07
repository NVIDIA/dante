// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package build_nico_vm_images

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/build_nico_vm_images/types"
)

const TaskName = "build-nico-vm-images"
const Description = "Builds native NICo DPF VM images using published container inputs without deploying workloads"

type Task struct{ conf types.Config }

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	settings := conf.Tasks.BuildNicoVmImages
	settings.ImageRegistry = settings.ImageRegistry.WithDefaults(conf.ImageRegistryDefaults())
	return Task{conf: settings}, nil
}
func (Task) GetName() string { return TaskName }
func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	r, e := nico_vm.BuildVMImages(t.conf)
	results.BuildNicoVmImages = &r
	return results, e
}
