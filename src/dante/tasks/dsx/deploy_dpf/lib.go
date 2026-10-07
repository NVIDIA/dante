// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package deploy_dpf

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/dpf"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_dpf/types"
)

const TaskName = "deploy-dpf"
const Description = "Deploys prepared DPF charts and manifests without builds or simulation modifications"

type Task struct {
	conf     types.Config
	workflow tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	settings := conf.Tasks.DeployDpf
	settings.ChartRegistry = settings.ChartRegistry.WithDefaults(conf.ChartRegistryDefaults())
	return Task{conf: settings, workflow: conf}, nil
}
func (Task) GetName() string { return TaskName }
func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	client := dpf.NewLocalClient()
	if t.conf.Local == nil || !*t.conf.Local {
		connection, err := dantessh.ConnectWithFallback(dantessh.ConnectWithFallbackRequest{Base: t.workflow.SSH, WorkspaceDir: t.workflow.Global.WorkspaceDir})
		if err != nil {
			return results, err
		}
		defer dantessh.CloseClient(connection.Client)
		client = dpf.NewClient(connection.Client)
	}
	result, err := client.Deploy(t.conf)
	results.DeployDpf = &result
	return results, err
}
