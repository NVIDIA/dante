// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_dsx_site

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_dsx_site/types"
)

const (
	TaskName    = "destroy-dsx-site"
	Description = "Stops the dsx-site simulator on the SSH target host and removes its units"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	if err := c.Tasks.DestroyDsxSite.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", TaskName, err)
	}
	return &Task{conf: c.Tasks.DestroyDsxSite, workflowConf: c}, nil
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
	extra := map[string]string{"DSX_SITE_PURGE": "false"}
	if t.conf.Purge != nil && *t.conf.Purge {
		extra["DSX_SITE_PURGE"] = "true"
	}
	removeContainer := t.conf.RemoveContainer != nil && *t.conf.RemoveContainer
	log.Info("destroying dsx-site", "purge", extra["DSX_SITE_PURGE"], "remove_container", removeContainer,
		"assets_sha256", digest, "host_container", t.conf.ContainerEnabled())
	if _, err := client.Run(digest, "dsx-site.sh", extra, "destroy"); err != nil {
		return r, fmt.Errorf("%s: %w", TaskName, err)
	}
	if removeContainer {
		if err := client.RemoveHostContainer(digest); err != nil {
			return r, fmt.Errorf("%s: %w", TaskName, err)
		}
	}
	log.Info("dsx-site destroyed", "assets_sha256", digest)
	r.DestroyDsxSite = &types.Result{}
	return r, nil
}
