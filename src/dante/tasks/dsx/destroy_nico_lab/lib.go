// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_lab

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_lab/types"
)

const (
	TaskName    = "destroy-nico-lab"
	Description = "Performs explicitly confirmed NICo, K3s, registry-container, and generated-worktree cleanup"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyNicoLab, workflowConf: c}, nil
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
	sudoPassword := t.conf.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	result, err := nico_lab.NewClient(sshClient).Destroy(nico_lab.DestroyRequest{
		Confirm: t.conf.Confirm != nil && *t.conf.Confirm, CleanNICo: t.conf.CleanNico == nil || *t.conf.CleanNico, SourcePath: t.conf.SourcePath,
		LabSourcePath: t.conf.LabSourcePath, RemoveSource: t.conf.RemoveSource != nil && *t.conf.RemoveSource,
		RemoveImages: t.conf.RemoveImages != nil && *t.conf.RemoveImages, ImageRepositoryPrefix: t.conf.ImagePrefix,
		RemoveBuildCache:  t.conf.RemoveCache != nil && *t.conf.RemoveCache,
		BuildCacheBuilder: t.conf.CacheBuilder,
		BuildCacheFilter:  t.conf.CacheFilter,
		SudoPassword:      sudoPassword,
		UninstallK3s:      t.conf.UninstallK3s != nil && *t.conf.UninstallK3s,
		K3sRole:           t.conf.K3sRole, RemoveRegistry: t.conf.RemoveRegistry != nil && *t.conf.RemoveRegistry,
		RegistryName: t.conf.RegistryName, UseSudo: t.conf.UseSudo == nil || *t.conf.UseSudo,
	})
	if err != nil {
		return r, err
	}
	r.DestroyNicoLab = &types.Result{
		CleanedNICo: result.CleanedNICo, RemovedLabSource: result.RemovedLabSource,
		RemovedSource: result.RemovedSource, RemovedImages: result.RemovedImages,
		PrunedBuildCache: result.PrunedBuildCache,
		UninstalledK3s:   result.UninstalledK3s, RemovedRegistry: result.RemovedRegistry,
	}
	return r, nil
}
