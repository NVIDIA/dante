// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_lab_config

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/prepare_nico_lab_config/types"
)

const (
	stageName = "prepare-nico-lab-config"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the prepare-nico-lab-config stage: Creates a detached NICo
// worktree with explicit non-HA services and isolated admin and OOB networks.
// It records its result on prior.PrepareNicoLabConfig so later stages can
// consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.PrepareNicoLabConfig, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		if err := t.conf.ValidateSkippedChartSelection(prior.PrepareNicoLabConfig); err != nil {
			return err
		}
		log.Notice(stageName + " skipped")
		return nil
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	request := nico_lab.LabConfigRequest{
		ChartRegistry: t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults()),
		RMSAPIURL:     t.conf.RMS.APIURL, RMSEnforceTLS: t.conf.RMS.EnforceTLS == nil || *t.conf.RMS.EnforceTLS,
		SourcePath: t.conf.SourcePath, OutputPath: t.conf.OutputPath,
		ReplaceExisting: *t.conf.ReplaceExisting, SiteName: t.conf.SiteName,
		DPFEnabled:           t.conf.DPF.Enabled != nil && *t.conf.DPF.Enabled,
		MetalLBInternalRange: t.conf.MetalLBInternalRange, MetalLBExternalRange: t.conf.MetalLBExternalRange,
		LabAdminCIDR: t.conf.LabAdminCIDR, LabOOBCIDR: t.conf.LabOOBCIDR,
		SchedulableNodes: t.conf.SchedulableNodes, PostgresReplicas: t.conf.PostgresReplicas,
		VaultReplicas: t.conf.VaultReplicas,
	}
	if registry := prior.DeployNicoRegistry; registry != nil {
		request.LocalRegistryEndpoint = registry.Endpoint
	}
	if err := applyDPFArtifactDefaults(&request, t.conf.DPF, prior); err != nil {
		return err
	}
	request, err = lab.Apply(request, t.conf.Config)
	if err != nil {
		return err
	}
	result, err := nico_lab.NewClient(sshClient).PrepareLabConfig(request)
	if err != nil {
		return err
	}
	prior.PrepareNicoLabConfig = &types.Result{
		ChartSelection: t.conf.ChartSelectionFingerprint(),
		RMSAPIURL:      result.RMSAPIURL, RMSEnforceTLS: result.RMSEnforceTLS,
		DPFEnabled: result.DPFEnabled,
		SourcePath: result.SourcePath, SiteName: result.SiteName,
		MetalLBInternalRange: result.MetalLBInternalRange, MetalLBExternalRange: result.MetalLBExternalRange,
		LabAdminCIDR: result.LabAdminCIDR, LabOOBCIDR: result.LabOOBCIDR,
		SchedulableNodes: result.SchedulableNodes,
		PostgresReplicas: result.PostgresReplicas, VaultReplicas: result.VaultReplicas,
	}
	return nil
}
