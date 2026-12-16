// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package set_equipment_inventory

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/set_equipment_inventory/types"
)

const TaskName = "set-equipment-inventory"
const Description = "Prepares explicit simulated identities, boot NICs and private expected inventory from a supplied dataset"

type Task struct {
	conf      types.Config
	workspace string
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{c.Tasks.SetEquipmentInventory, c.Global.WorkspaceDir}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		return r, nil
	}
	req := t.conf.InventoryRequest
	req.Workspace = t.workspace
	if req.DatasetFile == "" && r.DeployStratumSim != nil && r.DeployStratumSim.BuilderExport != nil {
		req.DatasetFile = r.DeployStratumSim.BuilderExport.DatasetFile
	}
	result, e := nico_factory.PrepareInventory(req, danteexec.DefaultExecMode == "dry-run")
	r.SetEquipmentInventory = &result
	return r, e
}
