// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_storage_classes

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_storage_classes/types"
)

const (
	TaskName    = "deploy-storage-classes"
	Description = "Deploys storage classes to cluster"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing deploy-storage-classes")
	t := Task{
		workflowConf: c,
		conf:         c.Tasks.DeployStorageClasses,
		clients:      c.Clients(),
	}
	return &t, nil
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("skipping deploy-storage-classes step")
		return r, nil
	}

	// Switch behavior based on environment
	switch t.workflowConf.Global.Environment {
	case tasks.EnvironmentMicrok8s:
		return t.runMicrok8s(r)
	case tasks.EnvironmentGenericK8s:
		return t.runMicrok8s(r) // Same storage classes work for generic k8s (for now, better API to come)
	case tasks.EnvironmentEKS, tasks.EnvironmentNVCFBYOC:
		return t.runAWS(r)
	default:
		log.Notice(fmt.Sprintf("Storage class deployment not configured for environment: %s", t.workflowConf.Global.Environment))
		r.DeployStorageClasses = &types.Result{}
		return r, nil
	}
}
