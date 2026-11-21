// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
)

type machineReadinessAPI struct {
	fakeMachineFlowAPI
	observations []nico.MachineFlowMachine
}

func (f *machineReadinessAPI) GetMachine(context.Context, string) (nico.MachineFlowMachine, nico.LifecycleOperationResult, error) {
	i := min(f.machineCalls, len(f.observations)-1)
	f.machineCalls++
	return f.observations[i], passedOperation("observe-machine"), nil
}

func allocationHealthError() nico.MachineFlowMachine {
	return nico.MachineFlowMachine{ID: "host-1", Status: "Error", StatusHistory: []nico.MachineStatusHistory{{
		Status: "Error", Message: "Machine has one or more health probe alerts that prevents allocation",
	}}}
}

func TestMachineReadinessWaitsForAllocationHealthRecovery(t *testing.T) {
	api := &machineReadinessAPI{observations: []nico.MachineFlowMachine{
		allocationHealthError(), allocationHealthError(),
		{ID: "host-1", Status: "Initializing"}, {ID: "host-1", Status: "Ready"},
	}}
	result := &types.Result{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := (stage{}).pollMachineReady(ctx, 0, result, api, "host-1", "readiness")
	if err != nil || api.machineCalls != 4 {
		t.Fatalf("calls=%d error=%v", api.machineCalls, err)
	}
	if len(result.Transitions) != 3 || result.Transitions[0].State != "Error" ||
		result.Transitions[0].Message != allocationHealthError().StatusHistory[0].Message ||
		result.Transitions[1].State != "Initializing" || result.Transitions[2].State != "Ready" {
		t.Fatalf("actual health recovery not retained: %+v", result.Transitions)
	}
	if len(result.Operations) != 1 || !result.Operations[0].Passed || result.Operations[0].ActualTerminal != "Ready" {
		t.Fatalf("readiness must only pass on Ready: %+v", result.Operations)
	}
	if api.powerCalls != 0 || api.validationCalls != 0 || api.ensureCalls != 0 {
		t.Fatal("health polling submitted mutations")
	}
}

func TestMachineReadinessPersistentHealthErrorHonorsDeadline(t *testing.T) {
	api := &machineReadinessAPI{observations: []nico.MachineFlowMachine{allocationHealthError()}}
	result := &types.Result{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	err := (stage{}).pollMachineReady(ctx, time.Hour, result, api, "host-1", "readiness")
	if !errors.Is(err, context.DeadlineExceeded) || api.machineCalls != 1 || !strings.Contains(err.Error(), "host-1=Error") {
		t.Fatalf("persistent health error must fail at deadline: calls=%d error=%v", api.machineCalls, err)
	}
	if len(result.Operations) != 0 || len(result.Transitions) != 1 || result.Transitions[0].State != "Error" {
		t.Fatalf("unready machine reported success: %+v", result)
	}
}

func TestMachineReadinessOtherErrorsRemainTerminal(t *testing.T) {
	for _, message := range []string{"Machine has failed SKU verification", "Machine measurements failed signature check", ""} {
		t.Run(message, func(t *testing.T) {
			machine := allocationHealthError()
			// Retain an older health alert to ensure it cannot mask this cause.
			machine.StatusHistory = append([]nico.MachineStatusHistory{{Status: "Error", Message: message}}, machine.StatusHistory...)
			api := &machineReadinessAPI{observations: []nico.MachineFlowMachine{machine, {Status: "Ready"}}}
			result := &types.Result{}
			err := (stage{}).pollMachineReady(context.Background(), 0, result, api, "host-1", "readiness")
			if err == nil || api.machineCalls != 1 || len(result.Operations) != 1 || result.Operations[0].Passed {
				t.Fatalf("terminal error retried: calls=%d operations=%+v error=%v", api.machineCalls, result.Operations, err)
			}
		})
	}
}

func missingOnSiteError() nico.MachineFlowMachine {
	return nico.MachineFlowMachine{ID: "host-1", Status: "Error", StatusHistory: []nico.MachineStatusHistory{{
		Status: "Error", Message: "Machine is missing on Site",
	}}}
}

// REST marks a new machine missing when it processes an inventory collected
// before the machine existed, and clears it with the next inventory.
func TestMachineReadinessWaitsForAMachineMissingFromOneInventory(t *testing.T) {
	api := &machineReadinessAPI{observations: []nico.MachineFlowMachine{
		missingOnSiteError(), missingOnSiteError(), {ID: "host-1", Status: "Initializing"}, {ID: "host-1", Status: "Ready"},
	}}
	result := &types.Result{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := (stage{}).pollMachineReady(ctx, 0, result, api, "host-1", "readiness")
	if err != nil || api.machineCalls != 4 {
		t.Fatalf("calls=%d error=%v", api.machineCalls, err)
	}
	if len(result.Transitions) != 3 || result.Transitions[0].Message != "Machine is missing on Site" || result.Transitions[2].State != "Ready" {
		t.Fatalf("the missing report was not retained: %+v", result.Transitions)
	}
	if len(result.Operations) != 1 || !result.Operations[0].Passed || result.Operations[0].ActualTerminal != "Ready" {
		t.Fatalf("readiness must only pass on Ready: %+v", result.Operations)
	}
}

func TestMachineReadinessAMachineThatStaysMissingIsTerminal(t *testing.T) {
	defer func(grace time.Duration) { machineMissingOnSiteGrace = grace }(machineMissingOnSiteGrace)
	machineMissingOnSiteGrace = 20 * time.Millisecond
	api := &machineReadinessAPI{observations: []nico.MachineFlowMachine{missingOnSiteError()}}
	result := &types.Result{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := (stage{}).pollMachineReady(ctx, 5*time.Millisecond, result, api, "host-1", "readiness")
	if err == nil || errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "entered terminal state Error: Machine is missing on Site") {
		t.Fatalf("a machine that stays missing must be terminal: %v", err)
	}
	if api.machineCalls < 2 || len(result.Operations) != 1 || result.Operations[0].Passed {
		t.Fatalf("calls=%d operations=%+v", api.machineCalls, result.Operations)
	}
}
