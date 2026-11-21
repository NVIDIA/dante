// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_dpf

import (
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/prepare_nico_dpf/types"
)

const stageName = "prepare-nico-dpf"

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
	// deferAPIRestart leaves the API server restart to RestartAPI.
	deferAPIRestart bool
}

// Run executes the prepare-nico-dpf stage: Prepares DPF boot images, CNI,
// modeled networks and NICo values for the existing MicroK8s control plane. It
// records its result on prior.PrepareNicoDpf so later stages can consume it,
// and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.PrepareNicoDpf, err
}

// RunBesidePrerequisites is Run for a caller that installs the cluster
// prerequisites at the same time. Enabling the DPF bootstrap authenticator
// restarts the API server, which would interrupt that install, so this leaves
// the restart pending. The caller runs RestartAPI once the install is done.
func RunBesidePrerequisites(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w, deferAPIRestart: true}.run(prior)
	return prior.PrepareNicoDpf, err
}

// RestartAPI performs the API server restart RunBesidePrerequisites left
// pending. It does nothing when no restart is pending.
func RestartAPI(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) error {
	if !Prepares(conf) || prior.PrepareNicoDpf == nil {
		return nil
	}
	return stage{conf: conf, workflowConf: w}.restartAPI(prior.PrepareNicoDpf)
}

// Prepares reports whether the stage prepares the lab with this configuration.
func Prepares(conf types.Config) bool {
	return (conf.Skip == nil || !*conf.Skip) && conf.DPF.Enabled != nil && *conf.DPF.Enabled
}

func (t stage) run(prior *stages.Results) error {
	if !Prepares(t.conf) {
		log.Notice(stageName + " skipped (DPF disabled)")
		return nil
	}
	return t.prepareDPF(prior)
}
