// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package diagnose_nico

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/diagnose_nico/types"
)

const (
	TaskName    = "diagnose-nico"
	Description = "Captures read-only Kubernetes state, events, pod descriptions, and container logs from a remote NICo cluster"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DiagnoseNico, workflowConf: c}, nil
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
	result, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).CollectDiagnostics(nico.DiagnosticsRequest{
		Namespaces:    t.conf.Namespaces,
		TailLines:     t.conf.TailLines,
		FollowSeconds: t.conf.FollowSeconds,
		RegistryName:  t.conf.RegistryName,
	})
	if err != nil {
		return r, err
	}
	r.DiagnoseNico = &types.Result{
		Namespaces: t.conf.Namespaces, ClusterStatus: result.ClusterStatus,
		RegistryPresent: result.RegistryPresent, NodeCount: result.NodeCount, ReadyNodeCount: result.ReadyNodeCount,
		PodCount: result.PodCount, RunningPodCount: result.RunningPodCount, CompletedPodCount: result.CompletedPodCount,
		PendingPodCount: result.PendingPodCount, FailedPodCount: result.FailedPodCount,
		TerminatingPodCount: result.TerminatingPodCount, RestartingPodCount: result.RestartingPodCount,
		DeploymentCount: result.DeploymentCount, ReadyDeploymentCount: result.ReadyDeploymentCount,
		StatefulSetCount: result.StatefulSetCount, ReadyStatefulSetCount: result.ReadyStatefulSetCount,
		DaemonSetCount: result.DaemonSetCount, ReadyDaemonSetCount: result.ReadyDaemonSetCount,
		JobCount: result.JobCount, FailedJobCount: result.FailedJobCount,
		PVCCount: result.PVCCount, BoundPVCCount: result.BoundPVCCount,
		HelmReleaseCount: result.HelmReleaseCount, DeployedHelmReleaseCount: result.DeployedHelmReleaseCount,
		WarningEventCount: result.WarningEventCount,
	}
	return r, nil
}
