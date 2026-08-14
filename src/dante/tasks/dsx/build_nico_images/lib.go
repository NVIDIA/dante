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
	Description = "Builds and publishes the unified NICo images using the supported upstream Makefile target"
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
		Target: t.conf.Target, BuilderName: t.conf.BuilderName, Architectures: t.conf.Architectures,
		RegistryInsecure: t.conf.RegistryInsecure == nil || *t.conf.RegistryInsecure,
		CreateCoreAlias:  t.conf.CreateCoreAlias == nil || *t.conf.CreateCoreAlias,
		Timeout:          t.conf.TimeoutSeconds,
	})
	if err != nil {
		return r, err
	}
	r.BuildNicoImages = &types.Result{
		Registry: result.Registry, Tag: result.Tag, Target: result.Target,
		Architectures: result.Architectures, Images: result.Images,
	}
	return r, nil
}
