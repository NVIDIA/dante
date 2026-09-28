// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_rms

import (
	"context"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/rms"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_rms/types"
	"strings"
)

const TaskName = "deploy-nico-rms"
const Description = "Installs a DANTE-owned RMS Helm release alongside NICo"

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoRms, workflowConf: c}, nil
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
	dryRun := dante_exec.DefaultExecMode == "dry-run"
	client := rms.Client{Kube: kube.NewRemote(sshClient, t.workflowConf.GetKubeConfig(r), dryRun), DryRun: dryRun}
	repository, tag := t.conf.ImageRepository, t.conf.ImageTag
	if repository == "" && tag == "" && r.DeployNico != nil && r.DeployNico.BuildNicoSimulatorImages != nil {
		image := r.DeployNico.BuildNicoSimulatorImages.RMSImage
		if split := strings.LastIndex(image, ":"); split > strings.LastIndex(image, "/") {
			repository, tag = image[:split], image[split+1:]
		}
	}
	result, err := client.Deploy(context.Background(), rms.DeployRequest{
		ChartPath: t.conf.ChartPath, ValuesPath: t.conf.ValuesPath, ImageRepository: repository, ImageTag: tag,
		Namespace: t.conf.Namespace, Release: t.conf.Release, DatabaseMode: t.conf.DatabaseMode, ImagePullSecret: t.conf.ImagePullSecret,
		Insecure: t.conf.Insecure != nil && *t.conf.Insecure, WaitTimeoutSeconds: t.conf.WaitTimeoutSeconds,
	})
	if err != nil {
		return r, err
	}
	r.DeployNicoRms = &result
	return r, nil
}
