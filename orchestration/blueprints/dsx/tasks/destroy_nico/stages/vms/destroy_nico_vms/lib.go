// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_vms

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/destroy_nico_vms/types"
)

const (
	stageName = "destroy-nico-vms"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the destroy-nico-vms stage: Removes task-created Expected
// Machines, stops workspace-owned DPU image builds, detaches NICo Multus
// networks, removes exported VM bridges, destroys the managed-host VM stack,
// removes its user daemon, restores owned lingering, and optionally deletes
// its DANTE workspace. It records its result on prior.DestroyNicoVms so later
// stages can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DestroyNicoVms, err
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
	removedExpectedMachines, err := t.cleanupExpectedMachines(sshClient, prior)
	if err != nil {
		return err
	}
	if len(removedExpectedMachines) > 0 {
		log.Notice("Removed DANTE-owned NICo Expected Machines", "count", len(removedExpectedMachines))
	}
	return t.destroyDPF(sshClient, prior, removedExpectedMachines)
}
