// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_microk8s

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_microk8s/types"
)

const (
	TaskName    = "deploy-nico-microk8s"
	Description = "Installs or reuses MicroK8s with Multus networking on the remote NICo host"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoMicrok8s, workflowConf: c}, nil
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
	sudoPassword := t.conf.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	result, err := nico_lab.NewClient(sshClient).DeployMicrok8s(nico_lab.Microk8sRequest{
		SudoPassword:       sudoPassword,
		InstallIfMissing:   t.conf.InstallIfMissing != nil && *t.conf.InstallIfMissing,
		Channel:            t.conf.Channel,
		RestartExisting:    t.conf.RestartExisting != nil && *t.conf.RestartExisting,
		BridgeNetfilter:    t.conf.BridgeNetfilter != nil && *t.conf.BridgeNetfilter,
		ProxyMode:          t.conf.ProxyMode,
		EnableDNS:          t.conf.EnableDNS != nil && *t.conf.EnableDNS,
		EnableHostpath:     t.conf.EnableHostpath != nil && *t.conf.EnableHostpath,
		EnsureSchedulable:  t.conf.EnsureSchedulable != nil && *t.conf.EnsureSchedulable,
		InsecureRegistries: t.conf.InsecureRegistries,
		KubeconfigPath:     t.conf.KubeconfigPath,
		WaitTimeoutSeconds: t.conf.WaitTimeoutSeconds,
	})
	if err != nil {
		return r, err
	}
	r.DeployNicoMicrok8s = &types.Result{
		Channel: result.Channel, ContainerRuntime: result.ContainerRuntime,
		KubeconfigPath: result.KubeconfigPath, Status: result.Status,
	}
	return r, nil
}
