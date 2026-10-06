// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	dntypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"

	"github.com/creasty/defaults"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	deploytypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
)

type fakeMachineFlowAPI struct {
	powerCalls      int
	validationCalls int
	ensureCalls     int
	expectedCalls   int
	machineCalls    int
	listCalls       int
	siteCalls       int
	siteFailures    int
	beforeExpected  func() error
	expectedSpecs   []nico.ExpectedMachineSpec
	expectedResult  *nico.ExpectedMachine
	machineResult   *nico.MachineFlowMachine
	machineResults  map[string]nico.MachineFlowMachine
	machineError    error
	machinesResult  []nico.MachineFlowMachine
	machinesError   error
}

func (f *fakeMachineFlowAPI) FindSite(context.Context, string) (nico.MachineFlowSite, nico.LifecycleOperationResult, error) {
	f.siteCalls++
	if f.siteCalls <= f.siteFailures {
		operation := passedOperation("site")
		operation.Passed = false
		return nico.MachineFlowSite{}, operation, &nico.MachineFlowAPIError{Retryable: true}
	}
	return nico.MachineFlowSite{ID: "site-1", Name: "nico-local-dns-lab", Status: "Registered"}, passedOperation("site"), nil
}

func (f *fakeMachineFlowAPI) EnsureExpectedMachine(_ context.Context, spec nico.ExpectedMachineSpec) (nico.ExpectedMachine, bool, []nico.LifecycleOperationResult, error) {
	f.ensureCalls++
	f.expectedSpecs = append(f.expectedSpecs, spec)
	number := spec.Name[len(spec.Name)-1:]
	return nico.ExpectedMachine{
		ID: "expected-" + number, Name: spec.Name, SiteID: spec.SiteID,
		BMCMACAddress: spec.BMCMACAddress, ChassisSerialNumber: spec.ChassisSerialNumber,
		FallbackDPUSerialNumbers: spec.FallbackDPUSerialNumbers,
		ReconciliationAction:     nico.ExpectedResourceCreated,
		DPFEnabled:               spec.IsDPFEnabled,
	}, true, []nico.LifecycleOperationResult{passedOperation("ensure-expected-machine")}, nil
}

func (f *fakeMachineFlowAPI) GetExpectedMachine(_ context.Context, id string) (nico.ExpectedMachine, nico.LifecycleOperationResult, error) {
	f.expectedCalls++
	if f.beforeExpected != nil {
		if err := f.beforeExpected(); err != nil {
			return nico.ExpectedMachine{}, nico.LifecycleOperationResult{}, err
		}
	}
	if f.expectedResult != nil {
		result := *f.expectedResult
		if result.ID == "" {
			result.ID = id
		}
		return result, passedOperation("observe-expected-machine"), nil
	}
	return nico.ExpectedMachine{ID: id, MachineID: "host-machine-" + id[len(id)-1:]}, passedOperation("observe-expected-machine"), nil
}

func (f *fakeMachineFlowAPI) GetMachine(_ context.Context, id string) (nico.MachineFlowMachine, nico.LifecycleOperationResult, error) {
	f.machineCalls++
	if result, ok := f.machineResults[id]; ok {
		return result, passedOperation("observe-machine"), nil
	}
	if f.machineResult != nil || f.machineError != nil {
		result := nico.MachineFlowMachine{}
		if f.machineResult != nil {
			result = *f.machineResult
		}
		return result, passedOperation("observe-machine"), f.machineError
	}
	return nico.MachineFlowMachine{ID: id, Status: "Ready"}, passedOperation("observe-machine"), nil
}

func (f *fakeMachineFlowAPI) ListMachines(context.Context) ([]nico.MachineFlowMachine, nico.LifecycleOperationResult, error) {
	f.listCalls++
	return append([]nico.MachineFlowMachine(nil), f.machinesResult...), passedOperation("list-machines"), f.machinesError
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
	rearmCalls      int
	hostRearmCalls  int
	enrollmentCalls int
	lastRearm       nico_vm.RearmDPUsRequest
	lastHostRearm   nico_vm.RearmHostsRequest
}

func (f *fakeMachineFlowVM) RearmDPUs(req nico_vm.RearmDPUsRequest) error {
	f.rearmCalls++
	f.lastRearm = req
	if len(req.DPUNumbers) != 3 {
		return fmt.Errorf("got %d DPU numbers", len(req.DPUNumbers))
	}
	return nil
}

func (f *fakeMachineFlowVM) RearmHosts(req nico_vm.RearmHostsRequest) error {
	f.hostRearmCalls++
	f.lastHostRearm = req
	return nil
}

func (f *fakeMachineFlowVM) ObserveDPUAgent(_ string, number int) (nico_vm.DPUAgentObservation, error) {
	f.enrollmentCalls++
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
	task := stage{conf: types.Config{
		SiteName: "nico-local-dns-lab", PollIntervalSeconds: 1,
		DiscoveryTimeoutSeconds: 1, DPUEnrollmentTimeoutSeconds: 1,
		PowerTimeoutSeconds: 1, ValidationTimeoutSeconds: 1,
		PowerMachineNumber: 1, PowerAction: "ForceRestart", RunMachineValidation: &runValidation,
		DHCPServerImage: "registry.example.test/nico/forge-dhcp-server:test",
	}}
	topology := nico_vm.DefaultManagedHostTopology()
	api := &fakeMachineFlowAPI{}
	vm := &fakeMachineFlowVM{}
	api.beforeExpected = func() error {
		if vm.rearmCalls != 1 || vm.enrollmentCalls != len(topology) {
			return fmt.Errorf("REST association observed before DPU enrollment: rearm=%d enrollment=%d", vm.rearmCalls, vm.enrollmentCalls)
		}
		return nil
	}
	enableCalls := 0
	coreLinkCalls := 0
	result, err := task.runMachineFlow(context.Background(), newResult(resolvedInputs{
		workingDirectory: "/home/devtech1/nico/vm", topology: topology,
	}), api, vm, nil, topology, func(context.Context) error {
		if api.ensureCalls != len(topology) {
			return fmt.Errorf("enabled Site Explorer after %d of %d Expected Machines", api.ensureCalls, len(topology))
		}
		enableCalls++
		return nil
	}, func(_ context.Context, _ *types.Result) error {
		if enableCalls != 1 || vm.rearmCalls != 0 {
			return fmt.Errorf("Core link barrier ran out of order: enable=%d rearm=%d", enableCalls, vm.rearmCalls)
		}
		coreLinkCalls++
		return nil
	}, func(_ context.Context, _ *types.Result) error {
		if coreLinkCalls != 1 || vm.rearmCalls != 0 {
			return fmt.Errorf("DPU boot override ran out of order: core_links=%d rearm=%d", coreLinkCalls, vm.rearmCalls)
		}
		return nil
	}, func(context.Context, *types.Result) (map[string]string, error) {
		return map[string]string{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Passed || len(result.ExpectedMachines) != 3 || len(result.DPUAgents) != 3 {
		t.Fatalf("unexpected result: %#v", result)
	}
	for _, spec := range api.expectedSpecs {
		if spec.HostLifecycleProfile["disableLockdown"] != true {
			t.Fatal("VM enrollment must preserve the vendored host lifecycle profile")
		}
	}
	for _, expected := range result.ExpectedMachines {
		if expected.ReconciliationAction != string(nico.ExpectedResourceCreated) {
			t.Fatalf("reconciliation action was not recorded: %#v", expected)
		}
	}
	if api.powerCalls != 1 || api.validationCalls != 1 || api.expectedCalls != len(topology) || vm.rearmCalls != 1 || enableCalls != 1 || coreLinkCalls != 1 {
		t.Fatalf("calls: power=%d validation=%d expected=%d rearm=%d enable=%d core_links=%d", api.powerCalls, api.validationCalls, api.expectedCalls, vm.rearmCalls, enableCalls, coreLinkCalls)
	}
	if vm.lastRearm.DHCPServerImage != "registry.example.test/nico/forge-dhcp-server:test" {
		t.Fatalf("DHCP server image was not passed to VM rearm: %#v", vm.lastRearm)
	}
	if result.Power == nil || !result.Power.Passed || result.Power.BeforeBootID == result.Power.AfterBootID {
		t.Fatalf("power evidence: %#v", result.Power)
	}
	if result.Validation == nil || !result.Validation.Passed || result.Validation.TerminalState != "Success" {
		t.Fatalf("validation evidence: %#v", result.Validation)
	}
}

func TestRunMachineFlowRegisterOnlyStopsAfterCoreLinkage(t *testing.T) {
	registerOnly := true
	dpfEnabled := true
	task := stage{conf: types.Config{
		SiteName: "nico-local-dns-lab", PollIntervalSeconds: 1,
		DiscoveryTimeoutSeconds: 1, RegisterOnly: &registerOnly,
		DPF: types.DPFConfig{Enabled: &dpfEnabled},
	}}
	topology := nico_vm.DefaultManagedHostTopology()
	api := &fakeMachineFlowAPI{}
	vm := &fakeMachineFlowVM{}
	enableCalls := 0
	coreLinkCalls := 0
	result, err := task.runMachineFlow(context.Background(), newResult(resolvedInputs{
		workingDirectory: "/home/devtech1/nico/vm", topology: topology,
	}), api, vm, nil, topology, func(context.Context) error {
		if api.ensureCalls != len(topology) {
			return fmt.Errorf("enabled Site Explorer after %d of %d Expected Machines", api.ensureCalls, len(topology))
		}
		enableCalls++
		return nil
	}, func(_ context.Context, _ *types.Result) error {
		coreLinkCalls++
		return nil
	}, func(context.Context, *types.Result) error {
		return fmt.Errorf("register-only flow must not set DPU boot overrides")
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Passed || len(result.ExpectedMachines) != 3 {
		t.Fatalf("unexpected registration result: %#v", result)
	}
	if vm.rearmCalls != 0 || api.expectedCalls != 0 || api.powerCalls != 0 || api.validationCalls != 0 || enableCalls != 1 || coreLinkCalls != 1 {
		t.Fatalf("register-only calls: rearm=%d expected=%d power=%d validation=%d enable=%d core_links=%d", vm.rearmCalls, api.expectedCalls, api.powerCalls, api.validationCalls, enableCalls, coreLinkCalls)
	}
	if result.Power != nil || result.Validation != nil || len(result.DPUAgents) != 0 {
		t.Fatalf("register-only recorded post-registration evidence: %#v", result)
	}
	for _, spec := range api.expectedSpecs {
		if !spec.IsDPFEnabled {
			t.Fatal("DPF registration did not reach the NICo client")
		}
	}
}

func TestRunMachineFlowPreservesNICoPowerCycles(t *testing.T) {
	for _, test := range []struct {
		name      string
		states    map[string]string
		readError error
		preserved []int
	}{
		{name: "undiscovered host still boots", states: map[string]string{}},
		{name: "ready host still rearms", states: map[string]string{"core-1": "Ready"}},
		{name: "initialization preserves power only for owned hosts", states: map[string]string{
			"core-1": "DPUInitializing/WaitingForPlatformPowerOff",
			"core-2": "DPUDiscovering/RebootAllDPUs",
			"core-3": "Ready",
		}, preserved: []int{1, 2}},
		{name: "read failure never powers hosts", readError: fmt.Errorf("Core unavailable")},
	} {
		t.Run(test.name, func(t *testing.T) {
			runValidation := false
			task := stage{conf: types.Config{SiteName: "nico-local-dns-lab", RunMachineValidation: &runValidation}}
			topology := nico_vm.DefaultManagedHostTopology()
			api, vm := &fakeMachineFlowAPI{}, &fakeMachineFlowVM{}
			result, err := task.runMachineFlow(context.Background(), newResult(resolvedInputs{
				workingDirectory: "/lab/vm", topology: topology,
			}), api, vm, nil, topology,
				func(context.Context) error { return nil },
				func(_ context.Context, result *types.Result) error {
					for index := range result.ExpectedMachines {
						result.ExpectedMachines[index].CoreMachineCandidateID = fmt.Sprintf("core-%d", index+1)
					}
					return nil
				},
				func(context.Context, *types.Result) error { return nil },
				func(context.Context, *types.Result) (map[string]string, error) {
					if vm.enrollmentCalls != 3 || vm.hostRearmCalls != 0 {
						t.Fatal("Core state must be observed after DPU enrollment and before host rearm")
					}
					return test.states, test.readError
				})
			if test.readError != nil {
				if err == nil || result.Passed || vm.hostRearmCalls != 0 || api.powerCalls != 0 {
					t.Fatalf("failed Core observation allowed host mutations: result=%+v vm=%+v error=%v", result, vm, err)
				}
				return
			}
			if err != nil || !result.Passed || vm.hostRearmCalls != 1 {
				t.Fatalf("result=%+v vm=%+v error=%v", result, vm, err)
			}
			if !slices.Equal(vm.lastHostRearm.HostNumbers, []int{1, 2, 3}) || !slices.Equal(vm.lastHostRearm.PreservePowerHostNumbers, test.preserved) {
				t.Fatalf("fabric/PXE preparation or power ownership changed: %+v", vm.lastHostRearm)
			}
		})
	}
}

func TestDPFMachineFlowRequiresProvisioningAndHostReadiness(t *testing.T) {
	for _, scenario := range []string{"ready", "failed", "register-only", "unassociated", "host-not-ready", "last-host-not-ready", "verification-failed"} {
		t.Run(scenario, func(t *testing.T) {
			enabled, registerOnly := true, scenario == "register-only"
			task := stage{conf: types.Config{DPF: types.DPFConfig{Enabled: &enabled}, RegisterOnly: &registerOnly,
				DiscoveryTimeoutSeconds: 1, PollIntervalSeconds: 1}}
			api, vm := &fakeMachineFlowAPI{}, &fakeMachineFlowVM{}
			if scenario == "unassociated" {
				api.expectedResult = &nico.ExpectedMachine{}
			}
			if scenario == "host-not-ready" {
				api.machineResult = &nico.MachineFlowMachine{Status: "HostInitializing"}
			}
			if scenario == "last-host-not-ready" {
				api.machineResults = map[string]nico.MachineFlowMachine{
					"host-machine-3": {ID: "host-machine-3", Status: "HostInitializing"},
				}
			}
			topology := nico_vm.DefaultManagedHostTopology()
			linked, waits, verifications := false, 0, 0
			api.beforeExpected = func() error {
				if waits != 1 || verifications != 0 {
					return fmt.Errorf("host enrollment must follow DPF waiting and precede guest verification")
				}
				return nil
			}
			waitForDPF := func(working string) error {
				waits++
				if working != "/lab/vm" || !linked || api.ensureCalls != len(topology) {
					t.Fatalf("DPF observation before enrollment: working=%s linked=%v calls=%d", working, linked, api.ensureCalls)
				}
				if scenario == "failed" {
					return fmt.Errorf("DPU entered Error")
				}
				return nil
			}
			observeDPF := &dpfObservationCallbacks{wait: waitForDPF, verify: func(working string) error {
				verifications++
				if working != "/lab/vm" || waits != 1 || api.expectedCalls != len(topology) || api.machineCalls != len(topology) {
					t.Fatalf("guest verification ran before every host was associated and Ready: waits=%d associations=%d readiness=%d", waits, api.expectedCalls, api.machineCalls)
				}
				if scenario == "verification-failed" {
					return fmt.Errorf("firmware verification failed")
				}
				return nil
			}}
			result, err := task.runMachineFlow(context.Background(), newResult(resolvedInputs{workingDirectory: "/lab/vm"}),
				api, vm, observeDPF, topology, func(context.Context) error { return nil },
				func(context.Context, *types.Result) error { linked = true; return nil },
				func(context.Context, *types.Result) error {
					t.Fatal("DPF must not set NICo PXE boot overrides")
					return nil
				}, nil)
			if api.ensureCalls != 3 || vm.rearmCalls != 0 || vm.enrollmentCalls != 0 || api.powerCalls != 0 || api.validationCalls != 0 {
				t.Fatalf("DPF replayed enrollment or entered the non-DPF lifecycle: api=%+v vm=%+v", api, vm)
			}
			for _, spec := range api.expectedSpecs {
				if !spec.IsDPFEnabled {
					t.Fatal("Expected Machine did not select DPF")
				}
				if spec.HostLifecycleProfile["disableLockdown"] != true {
					t.Fatal("DPF VM enrollment must preserve the vendored host lifecycle profile")
				}
			}
			if registerOnly {
				if err != nil || !result.Passed || waits != 0 || verifications != 0 || result.DPF != nil || api.expectedCalls != 0 || api.machineCalls != 0 {
					t.Fatalf("register-only result: %+v, %v", result, err)
				}
				return
			}
			if waits != 1 || result.DPF == nil {
				t.Fatalf("missing DPF observation: waits=%d result=%+v", waits, result)
			}
			if scenario == "failed" {
				if err == nil || result.Passed || result.DPF.Verified || result.DPF.ReadyDPUs != 0 || api.expectedCalls != 0 || verifications != 0 {
					t.Fatalf("failed DPF observation passed: %+v, %v", result, err)
				}
			} else if scenario == "unassociated" || scenario == "host-not-ready" || scenario == "last-host-not-ready" {
				if err == nil || result.Passed || result.DPF.Verified || result.DPF.ReadyDPUs != 0 || api.expectedCalls == 0 || verifications != 0 {
					t.Fatalf("DPF readiness hid incomplete host enrollment: %+v, %v", result, err)
				}
				if scenario == "unassociated" && api.machineCalls != 0 {
					t.Fatal("readiness queried without an enrolled Machine ID")
				}
				if scenario == "host-not-ready" && api.machineCalls == 0 {
					t.Fatal("enrolled host readiness was not checked")
				}
				if scenario == "last-host-not-ready" && api.machineCalls < len(topology) {
					t.Fatal("later host readiness was not checked")
				}
			} else if scenario == "verification-failed" {
				if err == nil || !strings.Contains(err.Error(), "firmware verification failed") || result.Passed || result.DPF.Verified || result.DPF.ReadyDPUs != 0 || verifications != 1 {
					t.Fatalf("guest verification failure was hidden: %+v, %v", result, err)
				}
				if result.Operations[len(result.Operations)-1].Passed {
					t.Fatal("failed guest verification was recorded as passing")
				}
			} else if err != nil || !result.Passed || !result.DPF.Verified || result.DPF.ReadyDPUs != 3 || verifications != 1 {
				t.Fatalf("DPF readiness evidence missing: %+v, %v", result, err)
			} else if api.expectedCalls != len(topology) || api.machineCalls != len(topology) {
				t.Fatalf("not all hosts were verified: associations=%d readiness=%d", api.expectedCalls, api.machineCalls)
			}
		})
	}
}

func TestDPFConfigDefaultsAndRejectsNonDPFVMs(t *testing.T) {
	conf := types.Config{}
	if err := defaults.Set(&conf); err != nil {
		t.Fatal(err)
	}
	if conf.DPF.Enabled == nil || !*conf.DPF.Enabled {
		t.Fatal("DPF must default to true")
	}
	err := (stage{conf: conf}).run(&stages.Results{Result: dntypes.Result{DeployNicoVms: &deploytypes.Result{}}})
	if err == nil || !strings.Contains(err.Error(), "DPF machine flow requires DPF-mode VMs") {
		t.Fatalf("expected rejection before any external work, got %v", err)
	}
}

func TestPollSiteWaitsForVisibility(t *testing.T) {
	task := stage{}
	api := &fakeMachineFlowAPI{siteFailures: 2}
	result := newResult(resolvedInputs{})
	site, err := task.pollSite(context.Background(), 0, result, api, "nico-local-dns-lab")
	if err != nil {
		t.Fatal(err)
	}
	if site.ID != "site-1" || api.siteCalls != 3 {
		t.Fatalf("site=%#v calls=%d", site, api.siteCalls)
	}
	if len(result.Transitions) != 2 || result.Transitions[0].State != "WaitingForVisibility" || result.Transitions[1].State != "Registered" {
		t.Fatalf("unexpected transitions: %#v", result.Transitions)
	}
}

func TestPollExpectedMachineCoreLinksWaitsForEveryMachineWithoutPublishingPredictedIDs(t *testing.T) {
	task := stage{}
	result := newResult(resolvedInputs{})
	result.ExpectedMachines = []types.ExpectedMachineResult{
		{ID: "expected-1", BMCMACAddress: "02:00:00:01:01:01", ChassisSerial: "chassis-1"},
		{ID: "expected-2", BMCMACAddress: "02:00:00:02:01:01", ChassisSerial: "chassis-2"},
	}
	calls := 0
	err := task.pollExpectedMachineCoreLinks(context.Background(), 0, result, func(context.Context) ([]nico.LinkedExpectedMachine, error) {
		calls++
		links := []nico.LinkedExpectedMachine{{
			ExpectedMachineID: "expected-1", BMCMACAddress: "02:00:00:01:01:01", ChassisSerialNumber: "chassis-1",
		}}
		if calls > 1 {
			links[0].MachineID = "predicted-host-1"
			links = append(links, nico.LinkedExpectedMachine{
				ExpectedMachineID: "expected-2", MachineID: "predicted-host-2",
				BMCMACAddress: "02:00:00:02:01:01", ChassisSerialNumber: "chassis-2",
			})
		}
		return links, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("link observations = %d, want 2", calls)
	}
	for _, expected := range result.ExpectedMachines {
		if expected.MachineID != "" {
			t.Fatalf("Core predicted Machine id leaked into REST result: %#v", result.ExpectedMachines)
		}
		if expected.CoreMachineCandidateID == "" {
			t.Fatalf("Core Machine candidate was not retained: %#v", result.ExpectedMachines)
		}
	}
	linked := 0
	for _, transition := range result.Transitions {
		if transition.State == "CoreMachineLinked" {
			linked++
		}
	}
	if linked != len(result.ExpectedMachines) {
		t.Fatalf("Core linkage transitions = %#v", result.Transitions)
	}
}

func TestPollExpectedMachineAssociationsMatchesUniqueRESTMachineIdentity(t *testing.T) {
	result := newResult(resolvedInputs{})
	result.SiteID = "site-1"
	result.ExpectedMachines = []types.ExpectedMachineResult{{
		ID: "expected-1", Name: "nico-local-host-1", CoreMachineCandidateID: "predicted-machine-1",
		BMCMACAddress: "02:00:00:01:00:04", ChassisSerial: "chassis-1",
	}}
	api := &fakeMachineFlowAPI{
		expectedResult: &nico.ExpectedMachine{},
		machinesResult: []nico.MachineFlowMachine{{
			ID: "actual-machine-1", SiteID: "site-1", Status: "DPUInitializing",
			Metadata: nico.MachineFlowMetadata{DMIData: nico.MachineFlowDMIData{ChassisSerial: "chassis-1"}},
		}},
	}
	if err := (stage{}).pollExpectedMachineAssociations(context.Background(), 0, result, api); err != nil {
		t.Fatal(err)
	}
	if result.ExpectedMachines[0].MachineID != "actual-machine-1" || api.listCalls != 1 || api.machineCalls != 0 {
		t.Fatalf("association result=%#v list calls=%d Machine calls=%d", result.ExpectedMachines[0], api.listCalls, api.machineCalls)
	}
	if len(result.Operations) != 1 || result.Operations[0].Name != "resolve-machine-association-by-identity" || !result.Operations[0].Passed {
		t.Fatalf("candidate confirmation evidence=%#v", result.Operations)
	}
	if result.Transitions[len(result.Transitions)-1].State != "AssociatedByIdentity" {
		t.Fatalf("candidate confirmation transitions=%#v", result.Transitions)
	}
}

func TestMatchingRESTMachinesRequiresSiteAndHardwareIdentity(t *testing.T) {
	result := newResult(resolvedInputs{})
	result.SiteID = "site-1"
	result.ExpectedMachines = []types.ExpectedMachineResult{{
		ID: "expected-1", BMCMACAddress: "02:00:00:01:00:04", ChassisSerial: "chassis-1",
	}}
	for name, machine := range map[string]nico.MachineFlowMachine{
		"serial number": {ID: "machine-1", SiteID: "site-1", SerialNumber: "chassis-1"},
		"DMI product": {
			ID: "machine-1", SiteID: "site-1",
			Metadata: nico.MachineFlowMetadata{DMIData: nico.MachineFlowDMIData{ProductSerial: "chassis-1"}},
		},
		"DMI chassis": {
			ID: "machine-1", SiteID: "site-1",
			Metadata: nico.MachineFlowMetadata{DMIData: nico.MachineFlowDMIData{ChassisSerial: "chassis-1"}},
		},
		"BMC MAC": {
			ID: "machine-1", SiteID: "site-1",
			Metadata: nico.MachineFlowMetadata{BMCInfo: nico.MachineFlowBMCInfo{MACAddress: "02:00:00:01:00:04"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			matches := matchingRESTMachines(result, 0, []nico.MachineFlowMachine{machine})
			if len(matches) != 1 {
				t.Fatalf("matching identity was rejected: %#v", machine)
			}
		})
	}
	for name, machine := range map[string]nico.MachineFlowMachine{
		"wrong site":     {ID: "machine-1", SiteID: "site-other", SerialNumber: "chassis-1"},
		"wrong identity": {ID: "machine-1", SiteID: "site-1", SerialNumber: "chassis-other"},
		"empty id":       {SiteID: "site-1", SerialNumber: "chassis-1"},
	} {
		t.Run(name, func(t *testing.T) {
			if matches := matchingRESTMachines(result, 0, []nico.MachineFlowMachine{machine}); len(matches) != 0 {
				t.Fatalf("mismatched REST Machine was accepted: %#v", machine)
			}
		})
	}
}

func TestPollExpectedMachineAssociationsUsesAuthoritativeRESTAssociation(t *testing.T) {
	result := newResult(resolvedInputs{})
	result.SiteID = "site-1"
	result.ExpectedMachines = []types.ExpectedMachineResult{{
		ID: "expected-1", Name: "nico-local-host-1", CoreMachineCandidateID: "predicted-machine-core", ChassisSerial: "chassis-1",
	}}
	api := &fakeMachineFlowAPI{expectedResult: &nico.ExpectedMachine{MachineID: "machine-rest"}}
	if err := (stage{}).pollExpectedMachineAssociations(context.Background(), 0, result, api); err != nil {
		t.Fatal(err)
	}
	if result.ExpectedMachines[0].MachineID != "machine-rest" || api.listCalls != 0 {
		t.Fatalf("REST association result=%#v list calls=%d", result.ExpectedMachines[0], api.listCalls)
	}
}

func TestPollExpectedMachineAssociationsRejectsAmbiguousIdentity(t *testing.T) {
	result := newResult(resolvedInputs{})
	result.SiteID = "site-1"
	result.ExpectedMachines = []types.ExpectedMachineResult{{
		ID: "expected-1", Name: "nico-local-host-1", CoreMachineCandidateID: "predicted-machine-1", ChassisSerial: "chassis-1",
	}}
	api := &fakeMachineFlowAPI{
		expectedResult: &nico.ExpectedMachine{},
		machinesResult: []nico.MachineFlowMachine{
			{ID: "machine-1", SiteID: "site-1", SerialNumber: "chassis-1"},
			{ID: "machine-2", SiteID: "site-1", SerialNumber: "chassis-1"},
		},
	}
	if err := (stage{}).pollExpectedMachineAssociations(context.Background(), 0, result, api); err == nil {
		t.Fatal("accepted ambiguous REST Machine identity")
	}
	if result.ExpectedMachines[0].MachineID != "" || len(result.Operations) != 1 || result.Operations[0].Passed {
		t.Fatalf("ambiguous association evidence=%#v result=%#v", result.Operations, result.ExpectedMachines[0])
	}
}

func TestPollExpectedMachineCoreLinksRejectsIdentityMismatch(t *testing.T) {
	result := newResult(resolvedInputs{})
	result.ExpectedMachines = []types.ExpectedMachineResult{{
		ID: "expected-1", BMCMACAddress: "02:00:00:01:01:01", ChassisSerial: "chassis-1",
	}}
	err := (stage{}).pollExpectedMachineCoreLinks(context.Background(), 0, result, func(context.Context) ([]nico.LinkedExpectedMachine, error) {
		return []nico.LinkedExpectedMachine{{
			ExpectedMachineID: "expected-1", MachineID: "predicted-host-1",
			BMCMACAddress: "02:00:00:09:09:09", ChassisSerialNumber: "chassis-1",
		}}, nil
	})
	if err == nil {
		t.Fatal("Core linkage accepted the wrong BMC identity")
	}
}

func TestResolveInputsSelectsOnlyFullLifecyclePopulation(t *testing.T) {
	task := stage{conf: types.Config{SourcePath: "/src"}}
	deployed := nico_vm.ManagedHostTopologyForCount(5, 2)
	hosts := make([]deploytypes.ManagedHostTopology, 0, len(deployed))
	for _, host := range deployed {
		hosts = append(hosts, deploytypes.ManagedHostTopology{
			Number: host.Number, HostName: host.HostName, DPUName: host.DPUName,
			HostBMCName: host.HostBMCName, BMCMACAddress: host.BMCMACAddress,
			DPUBMCMACAddress: host.DPUBMCMACAddress, ChassisSerial: host.ChassisSerial,
			DPUSerial: host.DPUSerial, ForceInjected: host.ForceInjected,
		})
	}
	resolved, err := task.resolveInputs(&stages.Results{Result: dntypes.Result{
		DeployNicoVms: &deploytypes.Result{WorkingDirectory: "/vm", ManagedHosts: hosts},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.topology) != 3 {
		t.Fatalf("resolved %d lifecycle hosts, want M-N = 3", len(resolved.topology))
	}
	for index, host := range resolved.topology {
		if host.Number != index+3 {
			t.Errorf("lifecycle host %d has number %d, want %d", index, host.Number, index+3)
		}
	}
}

func TestResolveInputsDPFFallbackPreservesDeployedExpectedMachines(t *testing.T) {
	enabled := true
	task := stage{conf: types.Config{
		WorkingDirectory: "/vm", SourcePath: "/src", Machines: 3,
		DPF: types.DPFConfig{Enabled: &enabled},
	}}
	hosts := make([]deploytypes.ManagedHostTopology, 0, 3)
	for _, host := range nico_vm.DefaultManagedHostTopology() {
		hosts = append(hosts, deploytypes.ManagedHostTopology{
			Number:        host.Number,
			HostName:      fmt.Sprintf("nico-local-dpf-host-%d", host.Number),
			DPUName:       fmt.Sprintf("nico-local-dpf-dpu-%d", host.Number),
			HostBMCName:   fmt.Sprintf("nico-local-dpf-host-bmc-%d", host.Number),
			BMCMACAddress: host.BMCMACAddress, DPUBMCMACAddress: host.DPUBMCMACAddress,
			DPUFactoryMACAddress: host.DPUFactoryMACAddress,
			ChassisSerial:        host.ChassisSerial, DPUSerial: host.DPUSerial,
		})
	}
	chained, err := task.resolveInputs(&stages.Results{Result: dntypes.Result{
		DeployNicoVms: &deploytypes.Result{DPFEnabled: true, WorkingDirectory: "/vm", ManagedHosts: hosts},
	}})
	if err != nil {
		t.Fatal(err)
	}
	fallback, err := task.resolveInputs(&stages.Results{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fallback, chained) {
		t.Fatalf("standalone DPF inputs differ from retained deployment: got %+v, want %+v", fallback, chained)
	}
	for i, host := range fallback.topology {
		got, want := expectedMachineSpec(task.conf, "site-1", host), expectedMachineSpec(task.conf, "site-1", chained.topology[i])
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("standalone DPF would change retained ExpectedMachine %d: got %+v, want %+v", host.Number, got, want)
		}
	}
}

func TestResolveInputsFallbackPreservesOrdinaryPopulation(t *testing.T) {
	for _, test := range []struct {
		name                  string
		machines, forceInject int
		enabled               *bool
	}{
		{name: "unset-default-count"},
		{name: "disabled-five-minus-two", machines: 5, forceInject: 2, enabled: new(bool)},
	} {
		t.Run(test.name, func(t *testing.T) {
			task := stage{conf: types.Config{WorkingDirectory: "/vm", SourcePath: "/src", Machines: test.machines,
				ForceInject: test.forceInject, DPF: types.DPFConfig{Enabled: test.enabled}}}
			resolved, err := task.resolveInputs(&stages.Results{})
			if err != nil {
				t.Fatal(err)
			}
			count := test.machines
			if count == 0 {
				count = 3
			}
			var want []nico_vm.ManagedHostTopology
			for _, host := range nico_vm.ManagedHostTopologyForCount(count, test.forceInject) {
				if !host.ForceInjected {
					want = append(want, host)
				}
			}
			if !reflect.DeepEqual(resolved.topology, want) {
				t.Fatalf("ordinary standalone topology changed: got %+v, want %+v", resolved.topology, want)
			}
		})
	}
}

func TestResolveInputsAllowsAllForceInjectedPopulationWithoutSource(t *testing.T) {
	deployed := nico_vm.ManagedHostTopologyForCount(2, 2)
	hosts := make([]deploytypes.ManagedHostTopology, 0, len(deployed))
	for _, host := range deployed {
		hosts = append(hosts, deploytypes.ManagedHostTopology{Number: host.Number, ForceInjected: host.ForceInjected})
	}
	resolved, err := (stage{}).resolveInputs(&stages.Results{Result: dntypes.Result{
		DeployNicoVms: &deploytypes.Result{WorkingDirectory: "/vm", ManagedHosts: hosts},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.topology) != 0 {
		t.Fatalf("resolved lifecycle hosts for all-force-injected population: %#v", resolved.topology)
	}
}

func TestTaskRunAllForceInjectedRestoresSiteExplorerMode(t *testing.T) {
	previousMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previousMode })

	deployed := nico_vm.ManagedHostTopologyForCount(2, 2)
	hosts := make([]deploytypes.ManagedHostTopology, 0, len(deployed))
	for _, host := range deployed {
		hosts = append(hosts, deploytypes.ManagedHostTopology{Number: host.Number, ForceInjected: host.ForceInjected})
	}
	results := &stages.Results{Result: dntypes.Result{DeployNicoVms: &deploytypes.Result{
		WorkingDirectory: "/home/devtech1/nico/vm",
		ManagedHosts:     hosts,
	}}}
	err := (stage{}).run(results)
	if err != nil {
		t.Fatal(err)
	}
	result := results.ExerciseNicoMachineFlow
	if result == nil || !result.Passed || len(result.ExpectedMachines) != 0 || len(result.Operations) != 1 {
		t.Fatalf("all-force-injected result = %#v", result)
	}
	if result.Operations[0].Name != "enable-site-explorer-machine-creation" {
		t.Fatalf("unexpected mode-restoration evidence: %#v", result.Operations)
	}
}

func TestTaskRunDryRunExercisesCompleteFlow(t *testing.T) {
	previousMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previousMode })
	task := stage{
		conf: types.Config{
			WorkingDirectory: "/home/devtech1/nico/vm", SourcePath: "/home/devtech1/src/nico",
			APIBaseURL: "http://nico.test", APITokenURL: "http://keycloak.test/token",
			APIClientID: "dante", APIClientSecret: "test-secret", APIOrganization: "test-org",
		},
		workflowConf: tasks.WorkflowConfig{},
	}
	results := &stages.Results{}
	err := task.run(results)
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
