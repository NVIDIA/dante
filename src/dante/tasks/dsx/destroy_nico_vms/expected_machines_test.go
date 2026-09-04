// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_vms

import (
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_vms/types"
	machine_flow_types "github.com/nvidia/dante/src/dante/tasks/dsx/exercise_nico_machine_flow/types"
)

func TestCreatedExpectedMachineIDsIncludesOnlyTaskOwnedCreations(t *testing.T) {
	results := tasks.WorkflowResults{ExerciseNicoMachineFlow: &machine_flow_types.Result{ExpectedMachines: []machine_flow_types.ExpectedMachineResult{
		{ID: "expected-created", Created: true},
		{ID: "expected-reused", Created: false},
		{ID: "expected-created", Created: true},
		{Created: true},
	}}}
	ids := createdExpectedMachineIDs(results)
	if len(ids) != 1 || ids[0] != "expected-created" {
		t.Fatalf("createdExpectedMachineIDs() = %v", ids)
	}
}

func TestExpectedMachineCleanupDryRun(t *testing.T) {
	previousMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previousMode })
	task := Task{conf: types.Config{
		SourcePath: "/home/devtech1/src/nico", APIBaseURL: "http://nico.test",
		APITokenURL: "http://keycloak.test/token", APIClientID: "dante",
		APIClientSecret: "test-secret", APIOrganization: "test-org",
	}}
	removed, err := task.cleanupExpectedMachines(nil, tasks.WorkflowResults{ExerciseNicoMachineFlow: &machine_flow_types.Result{
		ExpectedMachines: []machine_flow_types.ExpectedMachineResult{{ID: "expected-1", Created: true}, {ID: "expected-2", Created: true}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 || removed[0] != "expected-1" || removed[1] != "expected-2" {
		t.Fatalf("removed Expected Machines = %v", removed)
	}
}
