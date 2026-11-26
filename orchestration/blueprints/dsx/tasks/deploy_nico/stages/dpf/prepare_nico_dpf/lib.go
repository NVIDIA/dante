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
}

// Run executes the prepare-nico-dpf stage: Prepares DPF boot images, CNI,
// modeled networks and NICo values for the existing MicroK8s control plane. It
// records its result on prior.PrepareNicoDpf so later stages can consume it,
// and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.PrepareNicoDpf, err
}

func (t stage) run(prior *stages.Results) error {
	if (t.conf.Skip != nil && *t.conf.Skip) || t.conf.DPF.Enabled == nil || !*t.conf.DPF.Enabled {
		log.Notice(stageName + " skipped (DPF disabled)")
		return nil
	}
	return t.prepareDPF(prior)
}
