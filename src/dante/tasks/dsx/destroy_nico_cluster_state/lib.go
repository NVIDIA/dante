// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_cluster_state

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_cluster_state/types"
)

const (
	TaskName    = "destroy-nico-cluster-state"
	Description = "Deletes and verifies the complete NICo cluster footprint while preserving Kubernetes and cert-manager"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyNicoClusterState, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	if t.conf.Confirm == nil || !*t.conf.Confirm {
		return r, fmt.Errorf("%s requires confirm: true; cleanup deletes every NICo resource and its persistent data", TaskName)
	}

	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()

	result, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).DestroyClusterState(nico.DestroyClusterStateRequest{
		WaitTimeoutSeconds: t.conf.WaitTimeoutSeconds,
		SweepImage:         t.conf.SweepImage,
		LocalPathDirectory: t.conf.LocalPathDirectory,
		Confirm:            true,
	})
	if err != nil {
		return r, err
	}
	r.DestroyNicoClusterState = &types.Result{
		Removed: result.Removed, Verified: result.Verified,
		CertManagerPreserved:        result.CertManagerPreserved,
		PersistentDataRemoved:       result.PersistentDataRemoved,
		LocalPathProvisionerRemoved: result.LocalPathProvisionerRemoved,
	}
	return r, nil
}
