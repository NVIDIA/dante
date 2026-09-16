// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_nico_images

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/build_nico_images/types"
)

const (
	TaskName    = "build-nico-images"
	Description = "Builds and publishes unified NICo images, including machine-a-tron by default"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.BuildNicoImages, workflowConf: c}, nil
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
	result, err := nico_lab.NewClient(sshClient).BuildImages(nico_lab.BuildImagesRequest{
		SourcePath: t.conf.SourcePath, Registry: t.conf.Registry, Tag: t.conf.Tag,
		Target: t.conf.Target, BuilderName: t.conf.BuilderName,
		RegistryInsecure:    t.conf.RegistryInsecure == nil || *t.conf.RegistryInsecure,
		IncludeMachineATron: t.conf.IncludeMachineATron == nil || *t.conf.IncludeMachineATron,
		DPFEnabled:          t.conf.DPF.Enabled != nil && *t.conf.DPF.Enabled,
		DPFChartVersion:     t.conf.DPF.ChartVersion,
		DPFBuildVersion:     t.conf.DPF.BuildVersion,
		Timeout:             t.conf.TimeoutSeconds,
	})
	if err != nil {
		return r, err
	}
	r.BuildNicoImages = &types.Result{
		SourcePath: result.SourcePath, Registry: result.Registry, Tag: result.Tag, Target: result.Target,
		Architecture: result.Architecture, Images: result.Images,
		DPFEnabled: result.DPFEnabled, DPFCharts: result.DPFCharts,
	}
	return r, nil
}
