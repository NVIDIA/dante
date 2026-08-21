// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico

import (
	"errors"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_nico/types"
	"gotest.tools/v3/assert"
)

type fakeValidationClient struct {
	result      nico.ValidationResult
	validateErr error
	healthErr   error
	request     *nico.ValidationRequest
}

func (f fakeValidationClient) RunHealthCheck(string) error { return f.healthErr }

func (f fakeValidationClient) Validate(request nico.ValidationRequest) (nico.ValidationResult, error) {
	if f.request != nil {
		*f.request = request
	}
	return f.result, f.validateErr
}

func TestValidateNicoDryRunUsesSyntheticNamespaceData(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	task := Task{workflowConf: tasks.WorkflowConfig{}}
	result, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, result.ValidateNico != nil)
	assert.Assert(t, result.ValidateNico.Passed)
	assert.Equal(t, len(result.ValidateNico.Namespaces), len(defaultNamespaceChecks()))
	assert.Equal(t, len(result.ValidateNico.Resources), len(defaultResourceChecks()))
	assert.Assert(t, len(result.ValidateNico.Resources) > 0)
	assert.Equal(t, result.ValidateNico.Resources[0].Component, "Core")
}

func TestDefaultResourceChecksCoverManagedRuntimeDependencies(t *testing.T) {
	want := []string{
		"Deployment/nico-system/nico-bmc-proxy",
		"Deployment/nico-system/nico-hardware-health",
		"Deployment/nico-system/nico-ssh-console-rs",
		"StatefulSet/nico-system/nico-ntp",
		"Deployment/temporal/temporal-history",
		"Deployment/temporal/temporal-matching",
		"Deployment/temporal/temporal-worker",
		"StatefulSet/postgres/nico-pg-cluster",
		"StatefulSet/postgres/postgres",
		"StatefulSet/vault/vault",
		"Deployment/cert-manager/cert-manager",
		"Deployment/external-secrets/external-secrets",
		"DaemonSet/metallb-system/metallb-speaker",
	}
	got := make(map[string]bool)
	for _, check := range defaultResourceChecks() {
		got[check.Kind+"/"+check.Namespace+"/"+check.Name] = true
	}
	for _, key := range want {
		assert.Assert(t, got[key], "default resource check missing %s", key)
	}
}

func TestValidateNicoRetainsPartialDeploymentEvidence(t *testing.T) {
	tests := []struct {
		name    string
		kind    string
		message string
	}{
		{name: "missing required resource", kind: "Deployment", message: "not found"},
		{name: "stale observed generation", kind: "Deployment", message: "ready replicas 1/1; observed generation 4/5"},
		{name: "insufficient replicas", kind: "StatefulSet", message: "ready replicas 2/3; observed generation 5/5"},
		{name: "service with zero endpoints", kind: "Service", message: "ready endpoints 0"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := fakeValidationClient{result: nico.ValidationResult{
				Passed: false,
				Resources: []nico.ResourceResult{{
					Component: "failing component", Kind: test.kind, Namespace: "nico-system", Name: "broken",
					Desired: 1, Ready: 0, Passed: false, Message: test.message,
				}},
			}}
			result, err := (Task{}).runValidation(tasks.WorkflowResults{}, client)
			assert.ErrorContains(t, err, "required NICo validation gates failed")
			assert.Assert(t, result.ValidateNico != nil)
			assert.Assert(t, !result.ValidateNico.Passed)
			assert.Equal(t, len(result.ValidateNico.Resources), 1)
			assert.Equal(t, result.ValidateNico.Resources[0].Message, test.message)
		})
	}
}

func TestValidateNicoAllowsOptionalResourceFailure(t *testing.T) {
	optional := false
	task := Task{conf: types.Config{Resources: []types.ResourceCheck{{
		Component: "optional", Kind: "Deployment", Namespace: "nico-system", Name: "optional", Required: &optional,
	}}}}
	request := nico.ValidationRequest{}
	client := fakeValidationClient{result: nico.ValidationResult{
		Passed: true,
		Resources: []nico.ResourceResult{{
			Component: "optional", Kind: "Deployment", Namespace: "nico-system", Name: "optional",
			Passed: true, Message: "not found",
		}},
	}, request: &request}
	result, err := task.runValidation(tasks.WorkflowResults{}, client)
	assert.NilError(t, err)
	assert.Assert(t, result.ValidateNico.Passed)
	assert.Assert(t, result.ValidateNico.Resources[0].Passed)
	assert.Equal(t, len(request.Resources), 1)
	assert.Equal(t, request.Resources[0].Name, "optional")
}

func TestValidateNicoRetainsResultsWhenUpstreamHealthCheckFails(t *testing.T) {
	task := Task{conf: types.Config{SourcePath: "/srv/nico"}}
	client := fakeValidationClient{
		healthErr: errors.New("database unavailable"),
		result: nico.ValidationResult{
			Passed:    true,
			Resources: []nico.ResourceResult{{Component: "Core", Kind: "Deployment", Name: "nico-api", Passed: true}},
		},
	}
	result, err := task.runValidation(tasks.WorkflowResults{}, client)
	assert.ErrorContains(t, err, "upstream NICo health check failed")
	assert.Assert(t, result.ValidateNico != nil)
	assert.Assert(t, !result.ValidateNico.Passed)
	assert.Assert(t, result.ValidateNico.UpstreamHealthCheckRan)
	assert.Assert(t, !result.ValidateNico.UpstreamHealthCheckPassed)
	assert.ErrorContains(t, errors.New(result.ValidateNico.UpstreamHealthCheckMessage), "database unavailable")
	assert.Equal(t, len(result.ValidateNico.Resources), 1)
}

func TestValidateNicoRetainsEvidenceWhenCollectionFails(t *testing.T) {
	client := fakeValidationClient{
		validateErr: errors.New("kubectl query failed"),
		result: nico.ValidationResult{Resources: []nico.ResourceResult{{
			Component: "REST", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-api",
			Desired: 1, Ready: 0, Passed: false, Message: "query interrupted",
		}}},
	}
	result, err := (Task{}).runValidation(tasks.WorkflowResults{}, client)
	assert.ErrorContains(t, err, "collect exact NICo readiness evidence")
	assert.Assert(t, result.ValidateNico != nil)
	assert.Assert(t, !result.ValidateNico.Passed)
	assert.ErrorContains(t, errors.New(result.ValidateNico.ValidationMessage), "kubectl query failed")
	assert.Equal(t, result.ValidateNico.Resources[0].Message, "query interrupted")
}
