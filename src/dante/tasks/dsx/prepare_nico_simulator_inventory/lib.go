// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package prepare_nico_simulator_inventory

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/prepare_nico_simulator_inventory/types"
)

const TaskName = "prepare-nico-simulator-inventory"
const Description = "Prepares explicit simulated identities, boot NICs and private expected inventory from a supplied dataset"

type Task struct {
	conf      types.Config
	workspace string
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{c.Tasks.PrepareNicoSimulatorInventory, c.Global.WorkspaceDir}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		return r, nil
	}
	req := t.conf.InventoryRequest
	req.Workspace = t.workspace
	result, e := nico_factory.PrepareInventory(req, danteexec.DefaultExecMode == "dry-run")
	r.PrepareNicoSimulatorInventory = &result
	return r, e
}
