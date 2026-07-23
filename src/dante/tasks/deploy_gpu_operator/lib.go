// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_gpu_operator

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_gpu_operator/types"
)

const (
	TaskName    = "deploy-gpu-operator"
	Description = "Deploys GPU operator to Kubernetes cluster"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-gpu-operator")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployGpuOperator,
		clients:      c.Clients(),
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	cfg := t.conf
	if cfg.Skip {
		log.Notice("skipping gpu-operator deploy step")
		return r, nil
	}

	// Switch behavior based on environment
	switch t.workflowConf.Global.Environment {
	case tasks.EnvironmentMicrok8s:
		return t.runMicrok8s(r)
	case tasks.EnvironmentAKS:
		return t.runAKS(r)
	case tasks.EnvironmentGenericK8s, tasks.EnvironmentEKS, tasks.EnvironmentNVCFBYOC:
		return t.runGenericK8s(r)
	default:
		log.Notice(fmt.Sprintf("GPU operator deployment not configured for environment: %s", t.workflowConf.Global.Environment))
		r.DeployGpuOperator = &types.Result{}
		return r, nil
	}
}
