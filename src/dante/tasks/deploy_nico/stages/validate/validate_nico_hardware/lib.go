// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_hardware

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/validate_nico_hardware/types"
)

const (
	stageName = "validate-nico-hardware"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the validate-nico-hardware stage: Measures explicit hardware-
// network reachability gates without claiming full machine lifecycle
// certification. It records its result on prior.ValidateNicoHardware so later
// stages can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.ValidateNicoHardware, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	if len(t.conf.Checks) == 0 {
		return fmt.Errorf("validate-nico-hardware requires at least one explicit check")
	}
	checks := make([]nico_lab.HardwareCheck, 0, len(t.conf.Checks))
	for _, check := range t.conf.Checks {
		checks = append(checks, nico_lab.HardwareCheck{Name: check.Name, Address: check.Address, Timeout: check.TimeoutSeconds})
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	result, err := nico_lab.NewClient(sshClient).ValidateHardware(checks)
	if err != nil {
		return err
	}
	records := make([]types.CheckResult, 0, len(result))
	for _, check := range result {
		records = append(records, types.CheckResult{Name: check.Name, Address: check.Address, Reachable: check.Reachable, DurationMS: check.DurationMS})
	}
	prior.ValidateNicoHardware = &types.Result{Checks: records}
	return nil
}
