// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package publish_nico_vm_images

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/publish_nico_vm_images/types"
)

const TaskName = "publish-nico-vm-images"
const Description = "Publishes built VM images to explicitly configured OCI destinations"

type Task struct{ conf types.Config }

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	return Task{conf: conf.Tasks.PublishNicoVmImages}, nil
}
func (Task) GetName() string { return TaskName }
func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	result, err := nico_vm.PublishVMImages(t.conf)
	results.PublishNicoVmImages = &result
	return results, err
}
