// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_dsx_site

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_dsx_site/types"
)

const (
	TaskName    = "validate-dsx-site"
	Description = "Runs the dsx-site acceptance checks on the SSH target host"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	if err := c.Tasks.ValidateDsxSite.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", TaskName, err)
	}
	return &Task{conf: c.Tasks.ValidateDsxSite, workflowConf: c}, nil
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
	client := dsx_os_sim.NewClient(sshClient, t.conf.Site)
	digest, err := client.Stage()
	if err != nil {
		return r, fmt.Errorf("%s: %w", TaskName, err)
	}
	log.Info("checking dsx-site health", "assets_sha256", digest, "host_container", t.conf.ContainerEnabled())
	_, err = client.Run(digest, "dsx-site.sh", nil, "health")
	r.ValidateDsxSite = &types.Result{Passed: err == nil}
	if err != nil {
		return r, fmt.Errorf("%s: the dsx-site health check failed: %w", TaskName, err)
	}
	log.Info("dsx-site health check passed", "assets_sha256", digest)
	return r, nil
}
