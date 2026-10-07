// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package build_dpf

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/dpf"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/build_dpf/types"
)

const TaskName = "build-dpf"
const Description = "Builds and publishes DPF service images and charts independently of NICo deployment"

type Task struct {
	conf     types.Config
	workflow tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	settings := conf.Tasks.BuildDpf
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
	result, err := client.Build(t.conf)
	results.BuildDpf = &result
	return results, err
}
