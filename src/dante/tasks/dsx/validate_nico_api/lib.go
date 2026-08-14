// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_api

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico_api/types"
)

const (
	TaskName    = "validate-nico-api"
	Description = "Measures a NICo REST readiness or API request and requires the configured HTTP status"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ValidateNicoApi, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	result, err := nico_lab.NewClient(sshClient).ValidateAPI(nico_lab.APIRequest{
		URL: t.conf.URL, ExpectedStatus: t.conf.ExpectedStatus, TimeoutSeconds: t.conf.TimeoutSeconds,
		InsecureSkipVerify: t.conf.InsecureSkipVerify != nil && *t.conf.InsecureSkipVerify,
	})
	if err != nil {
		return r, err
	}
	r.ValidateNicoApi = &types.Result{URL: result.URL, StatusCode: result.StatusCode, DurationMS: result.DurationMS}
	return r, nil
}
