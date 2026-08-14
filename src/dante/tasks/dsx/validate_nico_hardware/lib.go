// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_hardware

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico_hardware/types"
)

const (
	TaskName    = "validate-nico-hardware"
	Description = "Measures explicit hardware-network reachability gates without claiming full machine lifecycle certification"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ValidateNicoHardware, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	if len(t.conf.Checks) == 0 {
		return r, fmt.Errorf("validate-nico-hardware requires at least one explicit check")
	}
	checks := make([]nico_lab.HardwareCheck, 0, len(t.conf.Checks))
	for _, check := range t.conf.Checks {
		checks = append(checks, nico_lab.HardwareCheck{Name: check.Name, Address: check.Address, Timeout: check.TimeoutSeconds})
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	result, err := nico_lab.NewClient(sshClient).ValidateHardware(checks)
	if err != nil {
		return r, err
	}
	records := make([]types.CheckResult, 0, len(result))
	for _, check := range result {
		records = append(records, types.CheckResult{Name: check.Name, Address: check.Address, Reachable: check.Reachable, DurationMS: check.DurationMS})
	}
	r.ValidateNicoHardware = &types.Result{Checks: records}
	return r, nil
}
