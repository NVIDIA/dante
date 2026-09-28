// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deregister_nico_machines

import (
	"context"
	"testing"

	dntypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"

	"gotest.tools/v3/assert"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	machine_flow_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/deregister_nico_machines/types"
)

type fakeMachineFlowSession struct {
	machines []nico.ExpectedMachine
	deleted  []string
}

func (f *fakeMachineFlowSession) FindSite(context.Context, string) (nico.MachineFlowSite, nico.LifecycleOperationResult, error) {
	return nico.MachineFlowSite{ID: "site-1", Name: "nico-local-dns-lab"}, passedOperation("resolve-machine-flow-site"), nil
}

func (f *fakeMachineFlowSession) ListExpectedMachines(context.Context, string) ([]nico.ExpectedMachine, nico.LifecycleOperationResult, error) {
	return f.machines, passedOperation("list-expected-machines"), nil
}

func (f *fakeMachineFlowSession) DeleteExpectedMachine(_ context.Context, id string) (nico.LifecycleOperationResult, error) {
	f.deleted = append(f.deleted, id)
	operation := passedOperation("delete-expected-machine")
	operation.ResourceID = id
	return operation, nil
}

func passedOperation(name string) nico.LifecycleOperationResult {
	return nico.LifecycleOperationResult{Name: name, Passed: true}
}

func TestConfiguredExpectedMachineIDsAreExplicitOrTaskCreated(t *testing.T) {
	conf := types.Config{ExpectedMachineIDs: []string{"explicit", "created", ""}}
	results := &stages.Results{Deploy: dntypes.Result{ExerciseNicoMachineFlow: &machine_flow_types.Result{ExpectedMachines: []machine_flow_types.ExpectedMachineResult{
		{ID: "created", Created: true}, {ID: "reused", Created: false}, {ID: "created", Created: true},
	}}}}
	assert.DeepEqual(t, configuredExpectedMachineIDs(conf, results), []string{"explicit", "created"})
}

func TestDeregisterAllSelectsEveryExpectedMachineInExactSite(t *testing.T) {
	all := true
	task := stage{conf: types.Config{DeregisterAll: &all, SiteName: "nico-local-dns-lab", PollIntervalSeconds: 1, DiscoveryTimeoutSeconds: 1}}
	session := &fakeMachineFlowSession{machines: []nico.ExpectedMachine{{ID: "expected-1"}, {ID: "expected-2"}}}
	result := &types.Result{DeregisterAll: true}
	ids, err := task.resolveAllCandidates(context.Background(), result, session)
	assert.NilError(t, err)
	assert.DeepEqual(t, ids, []string{"expected-1", "expected-2"})
	assert.NilError(t, deleteCandidates(context.Background(), result, session, ids))
	assert.DeepEqual(t, session.deleted, ids)
	assert.DeepEqual(t, result.RemovedExpectedMachineIDs, ids)
	assert.Equal(t, result.SiteID, "site-1")
}
