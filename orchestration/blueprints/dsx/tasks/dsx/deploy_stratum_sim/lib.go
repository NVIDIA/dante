// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_stratum_sim

import (
	"context"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_stratum_sim/types"
)

const (
	TaskName    = "deploy-stratum-sim"
	Description = "Deploys StratumSIM and publishes observed device management endpoints"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployStratumSim, workflowConf: c}, nil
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
	dryRun := danteexec.DefaultExecMode == "dry-run"
	cluster := kube.NewRemote(sshClient, t.workflowConf.GetKubeConfig(r), dryRun)
	httpClient := cluster.HTTPClient()
	defer httpClient.CloseIdleConnections()
	client := stratumsim.NewEquipmentClient(cluster, httpClient, dryRun)
	datasetFile, image := t.conf.DatasetFile, t.conf.Image
	if datasetFile == "" && r.SetEquipmentInventory != nil {
		datasetFile = r.SetEquipmentInventory.DatasetFile
	}
	imageBuild := t.conf.Build
	imageBuild.ImageRegistry = t.conf.ImageRegistry.WithDefaults(t.workflowConf.ImageRegistryDefaults())
	if (t.conf.BuildImage != nil && *t.conf.BuildImage) || (image == "" && imageBuild.ImageRegistry.Enabled() && (r.DeployNico == nil || r.DeployNico.BuildNicoSimulatorImages == nil)) {
		built, err := imagebuild.PrepareStratumSim(nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)), t.conf.BuildImage, imageBuild)
		if err != nil {
			return r, err
		}
		image = built
	} else if image == "" && r.DeployNico != nil && r.DeployNico.BuildNicoSimulatorImages != nil {
		image = r.DeployNico.BuildNicoSimulatorImages.StratumImage
	}
	pullSecrets, err := stratumsim.PrepareImagePullSecrets(nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)), image, t.conf.Namespace, t.workflowConf.NGC.APIKey, t.conf.ImagePullSecrets)
	if err != nil {
		return r, err
	}
	result, err := client.Deploy(context.Background(), stratumsim.Request{
		BuilderDesign:        t.conf.BuilderDesign,
		DatabaseStorageClass: t.conf.DatabaseStorageClass, RestoreImage: t.conf.RestoreImage,
		RedfishCompatibilityProxy: t.conf.RedfishCompatibilityProxy != nil && *t.conf.RedfishCompatibilityProxy,
		Workspace:                 t.workflowConf.Global.WorkspaceDir, Namespace: t.conf.Namespace, Name: t.conf.Name,
		RuntimeBinary: t.conf.RuntimeBinary, Image: image, DatasetFile: datasetFile, Racks: t.conf.Racks,
		RedfishSerialFormat:       t.conf.RedfishSerialFormat,
		InitialUEFIPasswordSecret: t.conf.InitialUEFIPasswordSecret,
		BootReceiptAuthSecret:     t.conf.BootReceiptAuthSecret,
		EndpointMode:              t.conf.EndpointMode,
		ImagePullSecrets:          pullSecrets, CPURequest: t.conf.CPURequest, CPULimit: t.conf.CPULimit,
		MemoryRequest: t.conf.MemoryRequest, MemoryLimit: t.conf.MemoryLimit, TimeoutSeconds: t.conf.TimeoutSeconds,
	})
	if err != nil {
		return r, err
	}
	r.DeployStratumSim = &result
	return r, nil
}
