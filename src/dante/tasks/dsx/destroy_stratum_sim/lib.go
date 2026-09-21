// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_stratum_sim

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_stratum_sim/types"
)

const (
	TaskName    = "destroy-stratum-sim"
	Description = "Removes one owned StratumSIM instance while retaining its namespace"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyStratumSim, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	if t.conf.Confirm == nil || !*t.conf.Confirm {
		return r, fmt.Errorf("%s requires confirm: true", TaskName)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	dryRun := danteexec.DefaultExecMode == "dry-run"
	cluster := kube.NewRemote(sshClient, t.workflowConf.GetKubeConfig(r), dryRun)
	if t.conf.SkipIfMicroK8sAbsent != nil && *t.conf.SkipIfMicroK8sAbsent {
		absent, err := cluster.MicroK8sAbsent(context.Background())
		if err != nil {
			return r, err
		}
		if absent {
			log.Notice(TaskName + " skipped: remote MicroK8s installation and data directories are absent")
			r.DestroyStratumSim = &types.Result{Removed: []string{}, SkipReason: "microk8s-absent"}
			return r, nil
		}
	}
	client := stratumsim.NewEquipmentClient(cluster, nil, dryRun)
	result, err := client.Destroy(context.Background(), stratumsim.DestroyRequest{
		Namespace: t.conf.Namespace, Name: t.conf.Name, Confirm: t.conf.Confirm != nil && *t.conf.Confirm,
	})
	if err != nil {
		return r, err
	}
	r.DestroyStratumSim = &result
	return r, nil
}
