// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_dsx_site

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim"
	site_types "github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim/types"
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
	var extra map[string]string
	if afterDeployAcceptance(r, t.conf.Site) {
		extra = map[string]string{"DSX_SITE_HEALTH_AFTER_DEPLOY": "true"}
	}
	log.Info("checking dsx-site health", "assets_sha256", digest, "host_container", t.conf.ContainerEnabled(),
		"after_deploy", extra != nil)
	_, err = client.Run(digest, "dsx-site.sh", extra, "health")
	r.ValidateDsxSite = &types.Result{Passed: err == nil}
	if err != nil {
		return r, fmt.Errorf("%s: the dsx-site health check failed: %w", TaskName, err)
	}
	log.Info("dsx-site health check passed", "assets_sha256", digest)
	return r, nil
}

// afterDeployAcceptance reports whether deploy-dsx-site ran its acceptance stage earlier in this workflow, for the
// simulator that this task checks (the same work_dir and host container). Only then may the health stage skip the
// checks that acceptance passed moments before (dsx-site.sh, stage_health); it still requires acceptance's record on
// the host, for the same assets and boot and at most 900 seconds old.
func afterDeployAcceptance(r tasks.WorkflowResults, site site_types.Site) bool {
	deployed := r.DeployDsxSite
	if deployed == nil || deployed.WorkDir != site.WorkDir {
		return false
	}
	container := ""
	if site.ContainerEnabled() {
		container = site.HostContainer.Name
	}
	if deployed.HostContainer != container {
		return false
	}
	for _, stage := range deployed.Stages {
		if stage == "all" || stage == "acceptance" {
			return true
		}
	}
	return false
}
