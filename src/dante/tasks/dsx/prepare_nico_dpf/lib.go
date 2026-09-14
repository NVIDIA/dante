// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_dpf

import (
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/prepare_nico_dpf/types"
)

const TaskName = "prepare-nico-dpf"
const Description = "Prepares DPF boot images, CNI, modeled networks and NICo values for the existing MicroK8s control plane"

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.PrepareNicoDpf, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if (t.conf.Skip != nil && *t.conf.Skip) || t.conf.DPF.Enabled == nil || !*t.conf.DPF.Enabled {
		log.Notice(TaskName + " skipped (DPF disabled)")
		return r, nil
	}
	return t.prepareDPF(r)
}
