// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_dpf"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
)

//go:embed scripts/dpf.sh
var observeDPFScript string

func observeDPF(sshClient dante_ssh.Client, workingDirectory string) error {
	if err := nico_dpf.ValidateWorkingDirectory(workingDirectory); err != nil {
		return err
	}
	_, err := dante_ssh.RunScriptStreamingWithEnv(sshClient, observeDPFScript, map[string]string{
		"DANTE_DPF_WORKING_DIRECTORY": workingDirectory,
	})
	return err
}

func (t stage) runDPFObservation(ctx context.Context, result *types.Result, api machineFlowSession, machineCount int, observeDPF func(string) error) (*types.Result, error) {
	result.DPF = &types.DPFResult{}
	if observeDPF == nil {
		return result, errors.New("observe DPF provisioning: callback is required")
	}
	// Expected Machine registration starts NICo/DPF reconciliation. The VM
	// deployment already configured the lab; this phase only waits and checks.
	err := observeDPF(result.WorkingDirectory)
	operation := localOperation("observe-dpf-provisioning", "DPF", "dpf://"+result.WorkingDirectory, "OperationalReady")
	if err != nil {
		operation.Passed = false
		operation.Message = err.Error()
		result.Operations = append(result.Operations, operation)
		return result, fmt.Errorf("observe DPF provisioning: %w", err)
	}
	result.Operations = append(result.Operations, operation)
	result.DPF.ReadyDPUs = machineCount
	result.DPF.Verified = true
	discoveryCtx, cancelDiscovery := context.WithTimeout(ctx, time.Duration(t.conf.DiscoveryTimeoutSeconds)*time.Second)
	err = t.pollExpectedMachineAssociations(discoveryCtx, time.Duration(t.conf.PollIntervalSeconds)*time.Second, result, api)
	cancelDiscovery()
	if err != nil {
		return result, err
	}
	for _, expected := range result.ExpectedMachines {
		readyCtx, cancelReady := context.WithTimeout(ctx, time.Duration(t.conf.DiscoveryTimeoutSeconds)*time.Second)
		err = t.pollMachineReady(readyCtx, time.Duration(t.conf.PollIntervalSeconds)*time.Second, result, api, expected.MachineID, "post-enrollment-machine-readiness")
		cancelReady()
		if err != nil {
			return result, err
		}
	}
	result.Passed = true
	return result, nil
}
