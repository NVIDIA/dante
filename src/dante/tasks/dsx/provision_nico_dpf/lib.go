// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package provision_nico_dpf

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_dpf"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/provision_nico_dpf/types"
)

const TaskName = "provision-nico-dpf"
const Description = "Provisions and verifies the modeled DPU cluster through the active DPF controllers"

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ProvisionNicoDpf, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if (t.conf.Skip != nil && *t.conf.Skip) || t.conf.DPF.Enabled == nil || !*t.conf.DPF.Enabled {
		log.Notice(TaskName + " skipped (DPF disabled)")
		return r, nil
	}
	working := t.conf.WorkingDirectory
	if working == "" && r.DeployNicoVms != nil {
		working = r.DeployNicoVms.WorkingDirectory
	}
	if working == "" && r.PrepareNicoDpf != nil {
		working = r.PrepareNicoDpf.WorkingDirectory
	}
	if r.DeployNicoVms != nil && !r.DeployNicoVms.DPFEnabled {
		return r, fmt.Errorf("provision-nico-dpf requires DPF-mode VMs")
	}
	ssh, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	if err := nico_dpf.NewClient(ssh).Phase(working, "provision"); err != nil {
		return r, err
	}
	r.ProvisionNicoDpf = &types.Result{WorkingDirectory: working, ReadyDPUs: 3, Verified: true}
	return r, nil
}
