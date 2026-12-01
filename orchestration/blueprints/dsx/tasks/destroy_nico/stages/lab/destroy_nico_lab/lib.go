// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_lab

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/lab/destroy_nico_lab/types"
)

const (
	stageName = "destroy-nico-lab"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the destroy-nico-lab stage: Performs explicitly confirmed NICo,
// K3s, registry-container, and generated-worktree cleanup. It records its
// result on prior.DestroyNicoLab so later stages can consume it, and also
// returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DestroyNicoLab, err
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
	sudoPassword := t.conf.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	result, err := nico_lab.NewClient(sshClient).WithKubeconfig(t.workflowConf.K8s.KubeConfigPath).Destroy(nico_lab.DestroyRequest{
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
		return err
	}
	prior.DestroyNicoLab = &types.Result{
		CleanedNICo: result.CleanedNICo, RemovedLabSource: result.RemovedLabSource,
		RemovedSource: result.RemovedSource, RemovedImages: result.RemovedImages,
		PrunedBuildCache: result.PrunedBuildCache,
		UninstalledK3s:   result.UninstalledK3s, RemovedRegistry: result.RemovedRegistry,
	}
	return nil
}
