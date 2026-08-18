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
	sourcePath := t.conf.SourcePath
	configPaths := append([]string(nil), t.conf.ConfigPaths...)
	if r.ConfigureNico != nil {
		if sourcePath == "" {
			sourcePath = r.ConfigureNico.SourcePath
		}
		if len(configPaths) == 0 {
			configPaths = []string{
				r.ConfigureNico.Prerequisites, r.ConfigureNico.Core, r.ConfigureNico.REST,
				r.ConfigureNico.Flow, r.ConfigureNico.SiteAgent, r.ConfigureNico.MetalLB,
			}
		}
	}
	result, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).CollectDiagnostics(nico.DiagnosticsRequest{
		Namespaces:    t.conf.Namespaces,
		TailLines:     t.conf.TailLines,
		FollowSeconds: t.conf.FollowSeconds,
		RegistryName:  t.conf.RegistryName,
		SourcePath:    sourcePath,
		ConfigPaths:   configPaths,
	})
	if err != nil {
		return r, err
	}
	r.DiagnoseNico = &types.Result{
		Namespaces: t.conf.Namespaces, ClusterStatus: result.ClusterStatus,
		KubernetesVersion: result.KubernetesVersion, SourceRevision: result.SourceRevision,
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
		WarningEventCount:     result.WarningEventCount,
		HelmReleases:          make([]types.HelmReleaseInventory, 0, len(result.HelmReleases)),
		ContainerImages:       make([]types.ContainerImageInventory, 0, len(result.ContainerImages)),
		ConfigurationVersions: make([]types.ConfigurationVersion, 0, len(result.ConfigurationVersions)),
	}
	for _, release := range result.HelmReleases {
		r.DiagnoseNico.HelmReleases = append(r.DiagnoseNico.HelmReleases, types.HelmReleaseInventory{
			Name: release.Name, Namespace: release.Namespace, Revision: release.Revision,
			Status: release.Status, Chart: release.Chart, AppVersion: release.AppVersion,
		})
	}
	for _, image := range result.ContainerImages {
		r.DiagnoseNico.ContainerImages = append(r.DiagnoseNico.ContainerImages, types.ContainerImageInventory{
			Namespace: image.Namespace, Pod: image.Pod, Container: image.Container, Image: image.Image, ImageID: image.ImageID,
		})
	}
	for _, version := range result.ConfigurationVersions {
		r.DiagnoseNico.ConfigurationVersions = append(r.DiagnoseNico.ConfigurationVersions, types.ConfigurationVersion{Path: version.Path, SHA256: version.SHA256})
	}
	return r, nil
}
