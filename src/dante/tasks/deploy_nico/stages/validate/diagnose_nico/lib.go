// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package diagnose_nico

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/diagnose_nico/types"
)

const (
	stageName = "diagnose-nico"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the diagnose-nico stage: Captures read-only Kubernetes state,
// events, pod descriptions, and container logs from a remote NICo cluster. It
// records its result on prior.DiagnoseNico so later stages can consume it, and
// also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DiagnoseNico, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	sourcePath := t.conf.SourcePath
	configPaths := append([]string(nil), t.conf.ConfigPaths...)
	if prior.ConfigureNico != nil {
		if sourcePath == "" {
			sourcePath = prior.ConfigureNico.SourcePath
		}
		if len(configPaths) == 0 {
			configPaths = []string{
				prior.ConfigureNico.Prerequisites, prior.ConfigureNico.Core, prior.ConfigureNico.REST,
				prior.ConfigureNico.Flow, prior.ConfigureNico.SiteAgent, prior.ConfigureNico.MetalLB,
			}
		}
	}
	result, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow)).WithRuntimeImages(t.workflowConf.Global.RuntimeImages).CollectDiagnostics(nico.DiagnosticsRequest{
		Namespaces:    t.conf.Namespaces,
		TailLines:     t.conf.TailLines,
		FollowSeconds: t.conf.FollowSeconds,
		RegistryName:  t.conf.RegistryName,
		SourcePath:    sourcePath,
		ConfigPaths:   configPaths,
	})
	if err != nil {
		return err
	}
	prior.DiagnoseNico = &types.Result{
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
		prior.DiagnoseNico.HelmReleases = append(prior.DiagnoseNico.HelmReleases, types.HelmReleaseInventory{
			Name: release.Name, Namespace: release.Namespace, Revision: release.Revision,
			Status: release.Status, Chart: release.Chart, AppVersion: release.AppVersion,
		})
	}
	for _, image := range result.ContainerImages {
		prior.DiagnoseNico.ContainerImages = append(prior.DiagnoseNico.ContainerImages, types.ContainerImageInventory{
			Namespace: image.Namespace, Pod: image.Pod, Container: image.Container, Image: image.Image, ImageID: image.ImageID,
		})
	}
	for _, version := range result.ConfigurationVersions {
		prior.DiagnoseNico.ConfigurationVersions = append(prior.DiagnoseNico.ConfigurationVersions, types.ConfigurationVersion{Path: version.Path, SHA256: version.SHA256})
	}
	return nil
}
