// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
)

type siteReadinessAPI struct {
	fakeMachineFlowAPI
	statuses   []string
	lastStatus string
}

func (f *siteReadinessAPI) FindSite(context.Context, string) (nico.MachineFlowSite, nico.LifecycleOperationResult, error) {
	i := min(f.siteCalls, len(f.statuses)-1)
	f.siteCalls++
	f.lastStatus = f.statuses[i]
	return nico.MachineFlowSite{ID: "site-1", Name: "nico-local-dns-lab", Status: f.lastStatus}, passedOperation("site"), nil
}

func (f *siteReadinessAPI) EnsureExpectedMachine(ctx context.Context, spec nico.ExpectedMachineSpec) (nico.ExpectedMachine, bool, []nico.LifecycleOperationResult, error) {
	if f.lastStatus != "Registered" {
		f.ensureCalls++
		return nico.ExpectedMachine{}, false, nil, errors.New("enrollment attempted before Site registration")
	}
	return f.fakeMachineFlowAPI.EnsureExpectedMachine(ctx, spec)
}

func TestMachineEnrollmentWaitsForSiteRegistration(t *testing.T) {
	registerOnly := true
	task := stage{conf: types.Config{SiteName: "nico-local-dns-lab", PollIntervalSeconds: 1, DiscoveryTimeoutSeconds: 5, RegisterOnly: &registerOnly}}
	api := &siteReadinessAPI{statuses: []string{"Pending", "Registered"}}
	topology := nico_vm.DefaultManagedHostTopology()
	result, err := task.runMachineFlow(context.Background(), newResult(resolvedInputs{}), api, &fakeMachineFlowVM{}, nil, topology,
		func(context.Context) error { return nil }, func(context.Context, *types.Result) error { return nil }, nil, nil)
	if err != nil || !result.Passed || api.siteCalls != 2 || api.ensureCalls != len(topology) {
		t.Fatalf("result=%+v site_calls=%d enrollments=%d error=%v", result, api.siteCalls, api.ensureCalls, err)
	}
	if len(result.Transitions) < 2 || result.Transitions[0].State != "WaitingForRegistration" || result.Transitions[1].State != "Registered" {
		t.Fatalf("missing Site registration evidence: %+v", result.Transitions)
	}
}

func TestSiteRegistrationTimeoutDoesNotEnrollMachines(t *testing.T) {
	for _, status := range []string{"Pending", "Error", "", "Unknown"} {
		t.Run(status, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
			defer cancel()
			api := &siteReadinessAPI{statuses: []string{status}}
			vm := &fakeMachineFlowVM{}
			result, err := (stage{}).runMachineFlow(ctx, newResult(resolvedInputs{}), api, vm, nil, nico_vm.DefaultManagedHostTopology(), nil, nil, nil, nil)
			if !errors.Is(err, context.DeadlineExceeded) || result.Passed || api.ensureCalls != 0 || vm.rearmCalls != 0 || api.siteCalls != 1 {
				t.Fatalf("result=%+v calls=%d enrollments=%d rearm=%d error=%v", result, api.siteCalls, api.ensureCalls, vm.rearmCalls, err)
			}
		})
	}
}
