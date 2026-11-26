// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"fmt"

	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"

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

func TestDPFMachineFlowRequiresProvisioningAndHostReadiness(t *testing.T) {
	for _, scenario := range []string{"ready", "failed", "register-only", "unassociated", "host-not-ready"} {
		t.Run(scenario, func(t *testing.T) {
			registerOnly := scenario == "register-only"
			task := stage{conf: types.Config{RegisterOnly: &registerOnly,
				DiscoveryTimeoutSeconds: 1, PollIntervalSeconds: 1}}
			api := &fakeMachineFlowAPI{}
			if scenario == "unassociated" {
				api.expectedResult = &nico.ExpectedMachine{}
			}
			if scenario == "host-not-ready" {
				api.machineResult = &nico.MachineFlowMachine{Status: "HostInitializing"}
			}
			topology := nico_vm.DefaultManagedHostTopology()
			linked, waits := false, 0
			api.beforeExpected = func() error {
				if waits != 1 {
					return fmt.Errorf("host enrollment checked before DPF provisioning")
				}
				return nil
			}
			observeDPF := func(working string) error {
				waits++
				if working != "/lab/vm" || !linked || api.ensureCalls != len(topology) {
					t.Fatalf("DPF observation before enrollment: working=%s linked=%v calls=%d", working, linked, api.ensureCalls)
				}
				if scenario == "failed" {
					return fmt.Errorf("DPU entered Error")
				}
				return nil
			}
			result, err := task.runMachineFlow(context.Background(), newResult(resolvedInputs{workingDirectory: "/lab/vm"}),
				api, observeDPF, topology, func(context.Context) error { return nil },
				func(context.Context, *types.Result) error { linked = true; return nil })
			if api.ensureCalls != 3 || api.powerCalls != 0 || api.validationCalls != 0 {
				t.Fatalf("DPF replayed enrollment or entered the non-DPF lifecycle: api=%+v", api)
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
				if err != nil || !result.Passed || waits != 0 || result.DPF != nil || api.expectedCalls != 0 || api.machineCalls != 0 {
					t.Fatalf("register-only result: %+v, %v", result, err)
				}
				return
			}
			if waits != 1 || result.DPF == nil {
				t.Fatalf("missing DPF observation: waits=%d result=%+v", waits, result)
			}
			if scenario == "failed" {
				if err == nil || result.Passed || result.DPF.Verified || result.DPF.ReadyDPUs != 0 || api.expectedCalls != 0 {
					t.Fatalf("failed DPF observation passed: %+v, %v", result, err)
				}
			} else if scenario == "unassociated" || scenario == "host-not-ready" {
				if err == nil || result.Passed || !result.DPF.Verified || api.expectedCalls == 0 {
					t.Fatalf("DPF readiness hid incomplete host enrollment: %+v, %v", result, err)
				}
				if scenario == "unassociated" && api.machineCalls != 0 {
					t.Fatal("readiness queried without an enrolled Machine ID")
				}
				if scenario == "host-not-ready" && api.machineCalls == 0 {
					t.Fatal("enrolled host readiness was not checked")
				}
			} else if err != nil || !result.Passed || !result.DPF.Verified || result.DPF.ReadyDPUs != 3 {
				t.Fatalf("DPF readiness evidence missing: %+v, %v", result, err)
			} else if api.expectedCalls != len(topology) || api.machineCalls != len(topology) {
				t.Fatalf("not all hosts were verified: associations=%d readiness=%d", api.expectedCalls, api.machineCalls)
			}
		})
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

func passedOperation(name string) nico.LifecycleOperationResult {
	return nico.LifecycleOperationResult{Name: name, Passed: true, ActualTerminal: "test"}
}
