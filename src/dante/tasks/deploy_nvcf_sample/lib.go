// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvcf_sample

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/nvcf_sample"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nvcf_sample/types"
)

const (
	TaskName    = "deploy-nvcf-sample"
	Description = "Deploys the local NVCF inference-endpoints sample on existing MicroK8s"
)

type Task struct {
	conf     types.Config
	workflow tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	return Task{conf: conf.Tasks.DeployNvcfSample, workflow: conf}, nil
}
func (Task) GetName() string { return TaskName }
func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		return results, nil
	}
	req := nvcf_sample.Request{Operation: "deploy", StateDir: t.conf.StateDir, Instance: t.conf.Instance, TimeoutSeconds: t.conf.TimeoutSeconds, BackendAddress: t.conf.BackendAddress, BackendPort: t.conf.BackendPort, ModelName: t.conf.ModelName, GPUProduct: t.conf.GPUProduct}
	if err := nvcf_sample.Validate(req); err != nil {
		return results, err
	}
	connection, err := dantessh.ConnectWithFallback(dantessh.ConnectWithFallbackRequest{Base: t.workflow.SSH, WorkspaceDir: t.workflow.Global.WorkspaceDir})
	if err != nil {
		return results, fmt.Errorf("connect to NVCF sample MicroK8s host: %w", err)
	}
	defer dantessh.CloseClient(connection.Client)
	if err := dantessh.RequireClient(connection.Client); err != nil {
		return results, err
	}
	result, err := nvcf_sample.NewClient(connection.Client).Run(req)
	results.DeployNvcfSample = &result
	return results, err
}
