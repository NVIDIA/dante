// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_api

import (
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	diagnose_types "github.com/nvidia/dante/src/dante/tasks/dsx/diagnose_nico/types"
	validate_types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico/types"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico_api/types"
	"gotest.tools/v3/assert"
)

func TestLifecycleDryRunUsesExistingTaskAndReadinessGate(t *testing.T) {
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = "" })
	task := Task{
		conf: types.Config{
			ValidationMode: "lifecycle", EnvironmentType: "simulator", ExpectedMachineCount: 10,
		},
		workflowConf: tasks.WorkflowConfig{},
	}
	result, err := task.Run(tasks.WorkflowResults{
		ValidateNico: passingReadiness(),
		DiagnoseNico: &diagnose_types.Result{SourceRevision: "dry-run", ContainerImages: []diagnose_types.ContainerImageInventory{{Image: "dry-run", ImageID: "dry-run"}}},
	})
	assert.NilError(t, err)
	assert.Assert(t, result.ValidateNicoApi != nil)
	assert.Assert(t, result.ValidateNicoApi.Lifecycle != nil)
	assert.Assert(t, result.ValidateNicoApi.Lifecycle.Passed)
	assert.Assert(t, !result.ValidateNicoApi.Lifecycle.Authenticated)
	assert.Equal(t, result.ValidateNicoApi.Lifecycle.MachineCount, 10)
	assert.Equal(t, result.ValidateNicoApi.Lifecycle.Certification, "read-only-dry-run")
	assert.Equal(t, len(result.ValidateNicoApi.Lifecycle.Skipped), 0)
	assert.Assert(t, result.ValidateNicoApi.Readiness.Passed)
	assert.Equal(t, result.ValidateNicoApi.Deployment.SourceRevision, "dry-run")
	assert.Assert(t, *result.ValidateNicoApi.Deployment.SourceRevisionMatches)
	assert.Equal(t, result.ValidateNicoApi.Lifecycle.Operations[0].Name, "workload-readiness")
	assert.Equal(t, result.ValidateNicoApi.Lifecycle.Operations[1].Name, "deployment-identity-correlation")
}

func TestLifecycleRequiresExactWorkloadReadiness(t *testing.T) {
	task := Task{conf: types.Config{ValidationMode: "lifecycle"}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "requires successful validate-nico")
	assert.Assert(t, result.ValidateNicoApi != nil)
	assert.Assert(t, !result.ValidateNicoApi.Lifecycle.Passed)
	assert.Equal(t, result.ValidateNicoApi.Lifecycle.Operations[0].Name, "workload-readiness")
	assert.Equal(t, result.ValidateNicoApi.Lifecycle.Skipped[0].Operation, "authenticated read-only NICo API operations")
}

func TestLifecycleRejectsContradictoryReadinessEvidence(t *testing.T) {
	readiness := passingReadiness()
	readiness.Resources[0].Passed = false
	task := Task{conf: types.Config{ValidationMode: "lifecycle"}}
	result, err := task.Run(tasks.WorkflowResults{ValidateNico: readiness})
	assert.ErrorContains(t, err, "contradicts its detailed evidence")
	assert.Equal(t, result.ValidateNicoApi.Lifecycle.Operations[0].ActualTerminal, "Failed")
	assert.Assert(t, !result.ValidateNicoApi.Lifecycle.Authenticated)
}

func TestLifecycleStopsBeforeAPIWhenDeploymentRevisionDoesNotMatch(t *testing.T) {
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = "" })
	task := Task{conf: types.Config{ValidationMode: "lifecycle", EnvironmentType: "simulator"}}
	result, err := task.Run(tasks.WorkflowResults{
		ValidateNico: passingReadiness(),
		DiagnoseNico: &diagnose_types.Result{SourceRevision: "different", ContainerImages: []diagnose_types.ContainerImageInventory{{Image: "nico", ImageID: "sha256:1"}}},
	})
	assert.ErrorContains(t, err, "does not match")
	assert.Assert(t, !result.ValidateNicoApi.Lifecycle.Authenticated)
	assert.Equal(t, result.ValidateNicoApi.Lifecycle.Operations[1].Name, "deployment-identity-correlation")
	assert.Assert(t, !result.ValidateNicoApi.Lifecycle.Operations[1].Passed)
}

func TestRejectsUnknownValidationMode(t *testing.T) {
	task := Task{conf: types.Config{ValidationMode: "unknown"}}
	_, err := task.Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "probe or lifecycle")
}

func passingReadiness() *validate_types.Result {
	return &validate_types.Result{
		Passed:     true,
		Namespaces: []validate_types.NamespaceResult{{Name: "nico-rest", PodCount: 1, ReadyPodCount: 1, Passed: true}},
		Resources:  []validate_types.ResourceResult{{Component: "REST", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-api", Desired: 1, Ready: 1, Passed: true}},
	}
}
