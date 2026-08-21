// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	diagnose_types "github.com/nvidia/dante/src/dante/tasks/dsx/diagnose_nico/types"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico/types"
	"gotest.tools/v3/assert"
)

type fakeAPIProbeClient struct {
	result nico_lab.APIResult
	err    error
}

func (f fakeAPIProbeClient) ValidateAPI(nico_lab.APIRequest) (nico_lab.APIResult, error) {
	return f.result, f.err
}

func TestLifecycleDryRunRunsAfterReadinessInValidateNico(t *testing.T) {
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = "" })
	task := Task{
		conf: types.Config{
			APIValidationMode: "lifecycle", EnvironmentType: "simulator", ExpectedMachineCount: 10,
		},
		workflowConf: tasks.WorkflowConfig{},
	}
	result, err := task.Run(tasks.WorkflowResults{
		DiagnoseNico: &diagnose_types.Result{SourceRevision: "dry-run", ContainerImages: []diagnose_types.ContainerImageInventory{{Image: "dry-run", ImageID: "dry-run"}}},
	})
	assert.NilError(t, err)
	assert.Assert(t, result.ValidateNico != nil)
	assert.Assert(t, result.ValidateNico.Passed)
	assert.Assert(t, result.ValidateNico.Lifecycle != nil)
	assert.Assert(t, result.ValidateNico.Lifecycle.Passed)
	assert.Assert(t, !result.ValidateNico.Lifecycle.Authenticated)
	assert.Equal(t, result.ValidateNico.Lifecycle.MachineCount, 10)
	assert.Equal(t, result.ValidateNico.Lifecycle.Certification, "read-only-dry-run")
	assert.Equal(t, len(result.ValidateNico.Lifecycle.Skipped), 0)
	assert.Equal(t, result.ValidateNico.Deployment.SourceRevision, "dry-run")
	assert.Assert(t, *result.ValidateNico.Deployment.SourceRevisionMatches)
	assert.Equal(t, result.ValidateNico.Lifecycle.Operations[0].Name, "workload-readiness")
	assert.Equal(t, result.ValidateNico.Lifecycle.Operations[1].Name, "deployment-identity-correlation")
}

func TestLifecycleRequiresExactWorkloadReadiness(t *testing.T) {
	task := Task{conf: types.Config{APIValidationMode: "lifecycle"}}
	result, err := task.runLifecycle(tasks.WorkflowResults{}, nil)
	assert.ErrorContains(t, err, "requires successful workload readiness")
	assert.Assert(t, result.ValidateNico != nil)
	assert.Assert(t, !result.ValidateNico.Lifecycle.Passed)
	assert.Equal(t, result.ValidateNico.Lifecycle.Operations[0].Name, "workload-readiness")
	assert.Equal(t, result.ValidateNico.Lifecycle.Skipped[0].Operation, "authenticated read-only NICo API operations")
}

func TestLifecycleRejectsContradictoryReadinessEvidence(t *testing.T) {
	readiness := passingReadiness()
	readiness.Resources[0].Passed = false
	task := Task{conf: types.Config{APIValidationMode: "lifecycle"}}
	result, err := task.runLifecycle(tasks.WorkflowResults{ValidateNico: readiness}, nil)
	assert.ErrorContains(t, err, "contradicts its detailed evidence")
	assert.Equal(t, result.ValidateNico.Lifecycle.Operations[0].ActualTerminal, "Failed")
	assert.Assert(t, !result.ValidateNico.Lifecycle.Authenticated)
}

func TestLifecycleStopsBeforeAPIWhenDeploymentRevisionDoesNotMatch(t *testing.T) {
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = "" })
	task := Task{conf: types.Config{APIValidationMode: "lifecycle", EnvironmentType: "simulator"}}
	result, err := task.Run(tasks.WorkflowResults{
		DiagnoseNico: &diagnose_types.Result{SourceRevision: "different", ContainerImages: []diagnose_types.ContainerImageInventory{{Image: "nico", ImageID: "sha256:1"}}},
	})
	assert.ErrorContains(t, err, "does not match")
	assert.Assert(t, !result.ValidateNico.Lifecycle.Authenticated)
	assert.Equal(t, result.ValidateNico.Lifecycle.Operations[1].Name, "deployment-identity-correlation")
	assert.Assert(t, !result.ValidateNico.Lifecycle.Operations[1].Passed)
}

func TestProbeRunsAfterReadiness(t *testing.T) {
	task := Task{conf: types.Config{APIValidationMode: "probe", APIExpectedStatus: 200}}
	result, err := task.runAPIValidation(tasks.WorkflowResults{ValidateNico: passingReadiness()}, nil, fakeAPIProbeClient{
		result: nico_lab.APIResult{URL: "https://nico.example.test/health", StatusCode: 200, DurationMS: 12},
	})
	assert.NilError(t, err)
	assert.Equal(t, result.ValidateNico.APIURL, "https://nico.example.test/health")
	assert.Equal(t, result.ValidateNico.APIStatusCode, 200)
	assert.Equal(t, result.ValidateNico.APIDurationMS, int64(12))
}

func TestRejectsUnknownAPIValidationMode(t *testing.T) {
	task := Task{conf: types.Config{APIValidationMode: "unknown"}}
	_, err := task.runAPIValidation(tasks.WorkflowResults{ValidateNico: passingReadiness()}, nil, nil)
	assert.ErrorContains(t, err, "disabled, probe, or lifecycle")
}

func passingReadiness() *types.Result {
	return &types.Result{
		Passed:     true,
		Namespaces: []types.NamespaceResult{{Name: "nico-rest", PodCount: 1, ReadyPodCount: 1, Passed: true}},
		Resources:  []types.ResourceResult{{Component: "REST", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-api", Desired: 1, Ready: 1, Passed: true}},
	}
}
