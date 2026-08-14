// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package configure_nico_registry_trust

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/configure_nico_registry_trust/types"
)

const (
	TaskName    = "configure-nico-registry-trust"
	Description = "Installs explicit K3s registry transport or certificate trust on the current cluster node"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.ConfigureNicoRegistryTrust, workflowConf: c}, nil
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
	result, err := nico_lab.NewClient(sshClient).ConfigureRegistryTrust(nico_lab.RegistryTrustRequest{
		Endpoint: t.conf.Endpoint, Insecure: t.conf.Insecure != nil && *t.conf.Insecure,
		CAFile: t.conf.CAFile, TargetPath: t.conf.TargetPath,
		UseSudo:    t.conf.UseSudo == nil || *t.conf.UseSudo,
		RestartK3s: t.conf.RestartK3s != nil && *t.conf.RestartK3s,
	})
	if err != nil {
		return r, err
	}
	r.ConfigureNicoRegistryTrust = &types.Result{Endpoint: result.Endpoint, TargetPath: result.TargetPath, Restarted: result.Restarted}
	return r, nil
}
