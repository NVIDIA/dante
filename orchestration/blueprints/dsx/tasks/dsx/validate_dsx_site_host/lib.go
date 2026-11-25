// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_dsx_site_host

import (
	"fmt"
	"strconv"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_dsx_site_host/types"
)

const (
	TaskName    = "validate-dsx-site-host"
	Description = "Checks that the SSH target host can run a dsx-site simulator and optionally applies settings that need no reboot"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	if err := c.Tasks.ValidateDsxSiteHost.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", TaskName, err)
	}
	return &Task{conf: c.Tasks.ValidateDsxSiteHost, workflowConf: c}, nil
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
	fix := t.conf.Fix != nil && *t.conf.Fix
	log.Info("checking the dsx-site host", "fix", fix, "min_cpus", t.conf.MinCPUs, "min_memory_gib", t.conf.MinMemoryGiB,
		"min_disk_gib", t.conf.MinDiskGiB, "host_container", t.conf.ContainerEnabled(), "assets_sha256", digest)
	out, err := client.RunOnHost(digest, "validate-host.sh", map[string]string{
		"DSX_SITE_CONTAINER":      strconv.FormatBool(t.conf.ContainerEnabled()),
		"DSX_SITE_FIX":            strconv.FormatBool(fix),
		"DSX_SITE_MIN_CPUS":       strconv.Itoa(t.conf.MinCPUs),
		"DSX_SITE_MIN_MEMORY_GIB": strconv.Itoa(t.conf.MinMemoryGiB),
		"DSX_SITE_MIN_DISK_GIB":   strconv.Itoa(t.conf.MinDiskGiB),
	})
	r.ValidateDsxSiteHost = &types.Result{Report: out}
	if err != nil {
		return r, fmt.Errorf("%s: the host cannot run dsx-site; see the FAIL lines above: %w", TaskName, err)
	}
	log.Info("the host can run dsx-site")
	return r, nil
}
