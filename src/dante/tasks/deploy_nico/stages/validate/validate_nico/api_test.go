// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	diagnose_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/diagnose_nico/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/validate/validate_nico/types"
	dntypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	"gotest.tools/v3/assert"
)

func TestStandaloneValidationRetainsForwardsOnlyForEnabledUI(t *testing.T) {
	task := stage{}
	closed := 0
	cleanup := func() { closed++ }
	assert.Assert(t, !task.retainUIEndpointForwards(cleanup, cleanup))
	enabled := true
	task.workflowConf.Global.Visualizer.Enabled = &enabled
	task.workflowConf.Global.Visualizer.NICoUI.Enabled = &enabled
	assert.Assert(t, task.retainUIEndpointForwards(cleanup, cleanup))
	assert.Equal(t, closed, 0)
	nico.StopRetainedEndpointTunnelCleanup("nico-validation-ui")
	assert.Equal(t, closed, 2)
}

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
	task := stage{
		conf: types.Config{
			APIValidationMode: "lifecycle", EnvironmentType: "simulator", ExpectedMachineCount: 10, APIClientSecret: "synthetic-validation-secret",
		},
		workflowConf: tasks.WorkflowConfig{},
	}
	result := &stages.Results{Result: dntypes.Result{
		DiagnoseNico: &diagnose_types.Result{SourceRevision: "dry-run", ContainerImages: []diagnose_types.ContainerImageInventory{{Image: "dry-run", ImageID: "dry-run"}}},
	}}
	err := task.run(result)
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
	task := stage{conf: types.Config{APIValidationMode: "lifecycle"}}
	result := &stages.Results{}
	err := task.runLifecycle(result, nil)
	assert.ErrorContains(t, err, "requires successful workload readiness")
	assert.Assert(t, result.ValidateNico != nil)
	assert.Assert(t, !result.ValidateNico.Lifecycle.Passed)
	assert.Equal(t, result.ValidateNico.Lifecycle.Operations[0].Name, "workload-readiness")
	assert.Equal(t, result.ValidateNico.Lifecycle.Skipped[0].Operation, "authenticated read-only NICo API operations")
}

func TestLifecycleRejectsContradictoryReadinessEvidence(t *testing.T) {
	readiness := passingReadiness()
	readiness.Resources[0].Passed = false
	task := stage{conf: types.Config{APIValidationMode: "lifecycle"}}
	result := &stages.Results{Result: dntypes.Result{ValidateNico: readiness}}
	err := task.runLifecycle(result, nil)
	assert.ErrorContains(t, err, "contradicts its detailed evidence")
	assert.Equal(t, result.ValidateNico.Lifecycle.Operations[0].ActualTerminal, "Failed")
	assert.Assert(t, !result.ValidateNico.Lifecycle.Authenticated)
}

func TestLifecycleStopsBeforeAPIWhenDeploymentRevisionDoesNotMatch(t *testing.T) {
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = "" })
	task := stage{conf: types.Config{APIValidationMode: "lifecycle", EnvironmentType: "simulator", APIClientSecret: "synthetic-validation-secret"}}
	result := &stages.Results{Result: dntypes.Result{
		DiagnoseNico: &diagnose_types.Result{SourceRevision: "different", ContainerImages: []diagnose_types.ContainerImageInventory{{Image: "nico", ImageID: "sha256:1"}}},
	}}
	err := task.run(result)
	assert.ErrorContains(t, err, "does not match")
	assert.Assert(t, !result.ValidateNico.Lifecycle.Authenticated)
	assert.Equal(t, result.ValidateNico.Lifecycle.Operations[1].Name, "deployment-identity-correlation")
	assert.Assert(t, !result.ValidateNico.Lifecycle.Operations[1].Passed)
}

func TestProbeRunsAfterReadiness(t *testing.T) {
	task := stage{conf: types.Config{APIValidationMode: "probe", APIExpectedStatus: 200}}
	result := &stages.Results{Result: dntypes.Result{ValidateNico: passingReadiness()}}
	err := task.runAPIValidation(result, nil, fakeAPIProbeClient{
		result: nico_lab.APIResult{URL: "https://nico.example.test/health", StatusCode: 200, DurationMS: 12},
	})
	assert.NilError(t, err)
	assert.Equal(t, result.ValidateNico.APIURL, "https://nico.example.test/health")
	assert.Equal(t, result.ValidateNico.APIStatusCode, 200)
	assert.Equal(t, result.ValidateNico.APIDurationMS, int64(12))
}

func TestRejectsUnknownAPIValidationMode(t *testing.T) {
	task := stage{conf: types.Config{APIValidationMode: "unknown"}}
	err := task.runAPIValidation(&stages.Results{Result: dntypes.Result{ValidateNico: passingReadiness()}}, nil, nil)
	assert.ErrorContains(t, err, "disabled, probe, or lifecycle")
}

func TestLifecycleEndpointForwardPlanUsesVisualizerPorts(t *testing.T) {
	enabled := true
	task := stage{workflowConf: tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
		NICoRESTProxy: tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalHost: "127.0.0.2", LocalPort: 28388, RemotePort: 38388},
		TemporalProxy: tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalHost: "127.0.0.3", LocalPort: 28088, RemotePort: 38088},
		KeycloakProxy: tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalHost: "127.0.0.4", LocalPort: 28082, RemotePort: 38082},
	}}}}
	request, endpoints := task.lifecycleEndpointForwardPlan()
	assert.Equal(t, request.RESTPort, 38388)
	assert.Equal(t, request.TemporalPort, 38088)
	assert.Equal(t, request.KeycloakPort, 38082)
	assert.Assert(t, request.KeycloakEnabled)
	assert.Equal(t, len(endpoints), 2)
	assert.Equal(t, endpoints[0].name, "NICo REST")
	assert.Equal(t, endpoints[0].host, "127.0.0.2")
	assert.Equal(t, endpoints[0].port, 28388)
	assert.Equal(t, endpoints[0].remotePort, 38388)
	assert.Equal(t, endpoints[1].name, "NICo Keycloak")
	assert.Equal(t, endpoints[1].host, "127.0.0.4")
	assert.Equal(t, endpoints[1].port, 28082)
	assert.Equal(t, endpoints[1].remotePort, 38082)
}

func TestLifecycleEndpointForwardPlanSkipsExplicitEndpoints(t *testing.T) {
	task := stage{conf: types.Config{
		APIBaseURL: "https://nico.example.test", APITokenURL: "https://identity.example.test/token",
	}}
	_, endpoints := task.lifecycleEndpointForwardPlan()
	assert.Equal(t, len(endpoints), 0)
}

func passingReadiness() *types.Result {
	return &types.Result{
		Passed:     true,
		Namespaces: []types.NamespaceResult{{Name: "nico-rest", PodCount: 1, ReadyPodCount: 1, Passed: true}},
		Resources:  []types.ResourceResult{{Component: "REST", Kind: "Deployment", Namespace: "nico-rest", Name: "nico-rest-api", Desired: 1, Ready: 1, Passed: true}},
	}
}
