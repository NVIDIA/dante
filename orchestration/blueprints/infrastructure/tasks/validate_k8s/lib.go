// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_k8s

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/kubectl"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/validate_k8s/types"
)

const (
	TaskName    = "validate-k8s"
	Description = "Validate Kubernetes cluster configuration"
)

type Task struct {
	conf         types.Config
	kubeClient   kubectl.Client
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		conf:         conf.Tasks.ValidateK8s,
		workflowConf: conf,
	}
	// Validate that we support the environment of the deployed cluster.
	switch conf.Global.Environment {
	case tasks.EnvironmentGenericK8s:
		// Environment OK
	default:
		t.conf.Skip = true
		log.Notice("ValidateK8s not implemented for environment", "env", conf.Global.Environment)
	}
	return t, nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: ValidateK8s skipped")
		return r, nil
	}
	kubeClient, err := kubectl.NewClient(kubectl.WithConfigPath(t.workflowConf.GetKubeConfig(r)))
	if err != nil {
		return r, fmt.Errorf("failed to create kubectl client: %w", err)
	}
	t.kubeClient = kubeClient
	switch t.workflowConf.Global.Environment {
	case tasks.EnvironmentGenericK8s:
		return t.validateGenericK8s(r)
	default:
		panic("Dev error. OVAS Environment changed, or wasn't validated on task init.")
	}
}

func (t Task) GetName() string {
	return TaskName
}
