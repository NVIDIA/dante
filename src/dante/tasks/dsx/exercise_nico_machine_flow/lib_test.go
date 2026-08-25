// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"fmt"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/exercise_nico_machine_flow/types"
)

type fakeMachineFlowAPI struct {
	powerCalls      int
	validationCalls int
	siteCalls       int
	siteFailures    int
}

func (f *fakeMachineFlowAPI) FindSite(context.Context, string) (nico.MachineFlowSite, nico.LifecycleOperationResult, error) {
	f.siteCalls++
	if f.siteCalls <= f.siteFailures {
		operation := passedOperation("site")
		operation.Passed = false
		return nico.MachineFlowSite{}, operation, &nico.MachineFlowAPIError{Retryable: true}
	}
	return nico.MachineFlowSite{ID: "site-1", Name: "nico-local-dns-lab"}, passedOperation("site"), nil
}

func (f *fakeMachineFlowAPI) EnsureExpectedMachine(_ context.Context, spec nico.ExpectedMachineSpec) (nico.ExpectedMachine, bool, []nico.LifecycleOperationResult, error) {
	number := spec.Name[len(spec.Name)-1:]
	return nico.ExpectedMachine{
		ID: "expected-" + number, Name: spec.Name, SiteID: spec.SiteID,
		BMCMACAddress: spec.BMCMACAddress, ChassisSerialNumber: spec.ChassisSerialNumber,
		FallbackDPUSerialNumbers: spec.FallbackDPUSerialNumbers, MachineID: "host-machine-" + number,
	}, true, []nico.LifecycleOperationResult{passedOperation("ensure-expected-machine")}, nil
}

func (f *fakeMachineFlowAPI) GetExpectedMachine(_ context.Context, id string) (nico.ExpectedMachine, nico.LifecycleOperationResult, error) {
	return nico.ExpectedMachine{ID: id, MachineID: "host-machine-" + id[len(id)-1:]}, passedOperation("observe-expected-machine"), nil
}

func (f *fakeMachineFlowAPI) GetMachine(_ context.Context, id string) (nico.MachineFlowMachine, nico.LifecycleOperationResult, error) {
	return nico.MachineFlowMachine{ID: id, Status: "Ready"}, passedOperation("observe-machine"), nil
}

func (f *fakeMachineFlowAPI) PowerMachine(_ context.Context, id, action string, acknowledge bool) (nico.LifecycleOperationResult, error) {
	f.powerCalls++
	return passedOperation("power-machine"), nil
}

func (f *fakeMachineFlowAPI) StartMachineValidation(_ context.Context, machineID string) (nico.MachineValidationRun, nico.LifecycleOperationResult, error) {
	f.validationCalls++
	return nico.MachineValidationRun{ValidationID: "validation-1", MachineID: machineID, Status: nico.MachineValidationStatus{State: "Started"}}, passedOperation("start-machine-validation"), nil
}

func (f *fakeMachineFlowAPI) ListMachineValidationRuns(_ context.Context, machineID string) ([]nico.MachineValidationRun, nico.LifecycleOperationResult, error) {
	return []nico.MachineValidationRun{{ValidationID: "validation-1", MachineID: machineID, Status: nico.MachineValidationStatus{State: "Success", Total: 1, Completed: 1}}}, passedOperation("observe-machine-validation"), nil
}

type fakeMachineFlowVM struct {
	rearmCalls int
}

func (f *fakeMachineFlowVM) RearmDPUs(req nico_vm.RearmDPUsRequest) error {
	f.rearmCalls++
	if len(req.DPUNumbers) != 3 {
		return fmt.Errorf("got %d DPU numbers", len(req.DPUNumbers))
	}
	return nil
}

func (f *fakeMachineFlowVM) ObserveDPUAgent(_ string, number int) (nico_vm.DPUAgentObservation, error) {
	return nico_vm.DPUAgentObservation{Number: number, Name: fmt.Sprintf("nico-local-dpu-%d", number), MachineID: fmt.Sprintf("dpu-machine-%d", number), Ready: true}, nil
}

func (f *fakeMachineFlowVM) ObserveHostBoot(_ string, number int, previousBootID string) (nico_vm.HostBootObservation, error) {
	bootID := "boot-before"
	if previousBootID != "" {
		bootID = "boot-after"
	}
	return nico_vm.HostBootObservation{Number: number, Name: fmt.Sprintf("nico-local-host-%d", number), BootID: bootID, Ready: true}, nil
}

func TestRunMachineFlowOwnsPollingAndSubmitsMutationsOnce(t *testing.T) {
	runValidation := true
	task := Task{conf: types.Config{
		SiteName: "nico-local-dns-lab", PollIntervalSeconds: 1,
		DiscoveryTimeoutSeconds: 1, DPUEnrollmentTimeoutSeconds: 1,
		PowerTimeoutSeconds: 1, ValidationTimeoutSeconds: 1,
		PowerMachineNumber: 1, PowerAction: "ForceRestart", RunMachineValidation: &runValidation,
	}}
	topology := nico_vm.DefaultManagedHostTopology()
	api := &fakeMachineFlowAPI{}
	vm := &fakeMachineFlowVM{}
	result, err := task.runMachineFlow(context.Background(), newResult(resolvedInputs{
		workingDirectory: "/home/devtech1/nico/vm", topology: topology,
	}), api, vm, topology)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Passed || len(result.ExpectedMachines) != 3 || len(result.DPUAgents) != 3 {
		t.Fatalf("unexpected result: %#v", result)
	}
	if api.powerCalls != 1 || api.validationCalls != 1 || vm.rearmCalls != 1 {
		t.Fatalf("calls: power=%d validation=%d rearm=%d", api.powerCalls, api.validationCalls, vm.rearmCalls)
	}
	if result.Power == nil || !result.Power.Passed || result.Power.BeforeBootID == result.Power.AfterBootID {
		t.Fatalf("power evidence: %#v", result.Power)
	}
	if result.Validation == nil || !result.Validation.Passed || result.Validation.TerminalState != "Success" {
		t.Fatalf("validation evidence: %#v", result.Validation)
	}
}

func TestRunMachineFlowRegisterOnlyStopsAfterAssociation(t *testing.T) {
	registerOnly := true
	task := Task{conf: types.Config{
		SiteName: "nico-local-dns-lab", PollIntervalSeconds: 1,
		DiscoveryTimeoutSeconds: 1, RegisterOnly: &registerOnly,
	}}
	topology := nico_vm.DefaultManagedHostTopology()
	api := &fakeMachineFlowAPI{}
	vm := &fakeMachineFlowVM{}
	result, err := task.runMachineFlow(context.Background(), newResult(resolvedInputs{
		workingDirectory: "/home/devtech1/nico/vm", topology: topology,
	}), api, vm, topology)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Passed || len(result.ExpectedMachines) != 3 {
		t.Fatalf("unexpected registration result: %#v", result)
	}
	if vm.rearmCalls != 0 || api.powerCalls != 0 || api.validationCalls != 0 {
		t.Fatalf("register-only mutations: rearm=%d power=%d validation=%d", vm.rearmCalls, api.powerCalls, api.validationCalls)
	}
	if result.Power != nil || result.Validation != nil || len(result.DPUAgents) != 0 {
		t.Fatalf("register-only recorded post-registration evidence: %#v", result)
	}
}

func TestPollSiteWaitsForVisibility(t *testing.T) {
	task := Task{}
	api := &fakeMachineFlowAPI{siteFailures: 2}
	result := newResult(resolvedInputs{})
	site, err := task.pollSite(context.Background(), 0, result, api, "nico-local-dns-lab")
	if err != nil {
		t.Fatal(err)
	}
	if site.ID != "site-1" || api.siteCalls != 3 {
		t.Fatalf("site=%#v calls=%d", site, api.siteCalls)
	}
	if len(result.Transitions) != 2 || result.Transitions[0].State != "WaitingForVisibility" || result.Transitions[1].State != "Resolved" {
		t.Fatalf("unexpected transitions: %#v", result.Transitions)
	}
}

func TestInitTaskRejectsWorkflowControlsThatCanReplayMutations(t *testing.T) {
	for name, control := range map[string]tasks.TaskControlConfig{
		"outer retries":       {MaxRetries: 2, MinSuccesses: 1},
		"multiple executions": {MaxRetries: 1, MinSuccesses: 1, NumExecutions: 2},
		"multiple successes":  {MaxRetries: 1, MinSuccesses: 2},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := InitTask(tasks.WorkflowConfig{TasksControlConfig: map[string]tasks.TaskControlConfig{TaskName: control}})
			if err == nil {
				t.Fatal("InitTask accepted replay-capable controls")
			}
		})
	}
}

func TestInitTaskAcceptsSingleAttemptControls(t *testing.T) {
	_, err := InitTask(tasks.WorkflowConfig{TasksControlConfig: map[string]tasks.TaskControlConfig{
		TaskName: {MaxRetries: 1, MinSuccesses: 1},
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTaskRunDryRunExercisesCompleteFlow(t *testing.T) {
	previousMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previousMode })
	task := Task{
		conf: types.Config{
			WorkingDirectory: "/home/devtech1/nico/vm", SourcePath: "/home/devtech1/src/nico",
			APIBaseURL: "http://nico.test", APITokenURL: "http://keycloak.test/token",
			APIClientID: "dante", APIClientSecret: "test-secret", APIOrganization: "test-org",
		},
		workflowConf: tasks.WorkflowConfig{},
	}
	results, err := task.Run(tasks.WorkflowResults{})
	if err != nil {
		t.Fatal(err)
	}
	result := results.ExerciseNicoMachineFlow
	if result == nil || !result.Passed || len(result.ExpectedMachines) != 3 || len(result.DPUAgents) != 3 {
		t.Fatalf("dry-run result = %#v", result)
	}
	if result.Power == nil || !result.Power.Passed || result.Validation == nil || !result.Validation.Passed {
		t.Fatalf("dry-run mutation evidence: power=%#v validation=%#v", result.Power, result.Validation)
	}
}

func passedOperation(name string) nico.LifecycleOperationResult {
	return nico.LifecycleOperationResult{Name: name, Passed: true, ActualTerminal: "test"}
}
