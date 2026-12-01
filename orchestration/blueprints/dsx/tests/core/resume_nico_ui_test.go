// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"fmt"
	mirage "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_mirage/types"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	ssh_types "github.com/nvidia/dante/src/dante/pkg/ssh/types"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/tasks"
	openapitypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_openapi/types"
	resttypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_rest/types"
	flowtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
	deploynico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	"gotest.tools/v3/assert"
)

// The backend services represent surviving remote forwards; the frontend
// listeners belong to each new DANTE process and must be recreated on resume.
type resumedUIFakeSSH struct {
	dante_ssh.Client
	backends map[string]string
	closed   atomic.Bool
}

func (c *resumedUIFakeSSH) Dial(network, address string) (net.Conn, error) {
	if c.closed.Load() {
		return nil, fmt.Errorf("SSH client is closed")
	}
	if backend, ok := c.backends[address]; ok {
		return net.Dial(network, backend)
	}
	return nil, fmt.Errorf("remote endpoint unavailable: %s", address)
}

func (c *resumedUIFakeSSH) Close() error {
	c.closed.Store(true)
	return nil
}

func resumeUIFixture(t *testing.T) (tasks.WorkflowConfig, tasks.WorkflowResults, *resumedUIFakeSSH) {
	t.Helper()
	enabled, disabled := true, false
	conf := tasks.WorkflowConfig{Global: tasks.GlobalConfig{Environment: tasks.EnvironmentNoop, ExitOnSuggestion: &disabled}}
	conf.Global.Visualizer.Enabled = &enabled
	conf.Global.Visualizer.NICoUI.Enabled = &enabled
	conf.Global.Visualizer.NICoUI.KubernetesStatus = &enabled
	conf.SSH.IPAddress = "nico-host.invalid"
	results := tasks.WorkflowResults{DeployNico: &deploynico.Result{DeployNicoRest: &resttypes.Result{KeycloakURL: "http://127.0.0.1:8889/proxy/nico-keycloak/"}, DeployNicoOpenapi: &openapitypes.Result{}}}
	ssh := &resumedUIFakeSSH{backends: make(map[string]string)}
	for i, proxy := range []*tasks.VisualizerHTTPProxyConfig{
		&conf.Global.Visualizer.NICoRESTProxy, &conf.Global.Visualizer.KeycloakProxy,
		&conf.Global.Visualizer.TemporalProxy, &conf.Global.Visualizer.NICoK8sProxy,
		&conf.Global.Visualizer.OpenAPIProxy,
	} {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		assert.NilError(t, err)
		port := listener.Addr().(*net.TCPAddr).Port
		// Reserve all frontend ports until the fixture is complete so the OS
		// cannot assign one of them to a later frontend or backend listener.
		defer listener.Close()
		*proxy = tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalHost: "127.0.0.1", LocalPort: port, RemotePort: 28000 + i}
		remotePort := proxy.RemotePort
		if i == 3 {
			remotePort = port // The deployed status proxy uses LocalPort.
		}
		remote := fmt.Sprintf("127.0.0.1:%d", remotePort)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "existing NICo service")
		}))
		t.Cleanup(server.Close)
		ssh.backends[remote] = strings.TrimPrefix(server.URL, "http://")
		if i == 4 {
			results.DeployNico.DeployNicoOpenapi.RemoteEndpoint = "http://" + remote
			proxy.RemotePort = 1 // This generic value must not replace the checkpointed OpenAPI port.
		}
	}
	return conf, results, ssh
}

func useResumeUIConnection(t *testing.T, client *resumedUIFakeSSH) *int {
	t.Helper()
	// Other workflow tests can retain dry-run groups in this process. Model a
	// new runner explicitly before installing this test's live connections.
	nico.StopRetainedEndpointTunnelCleanup(resumedNICoUITunnels)
	nico.StopRetainedEndpointTunnelCleanup(resumedNICoOpenAPITunnels)
	previousConnect, previousMode := connectResumedNICoUI, dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "standard"
	calls := new(int)
	connectResumedNICoUI = func(ssh_types.Config, string, string) (dante_ssh.Client, func(), error) {
		*calls++
		connection := &resumedUIFakeSSH{backends: client.backends}
		return connection, func() {
			_ = connection.Close()
			client.closed.Store(true)
		}, nil
	}
	t.Cleanup(func() {
		nico.StopRetainedEndpointTunnelCleanup(resumedNICoUITunnels)
		nico.StopRetainedEndpointTunnelCleanup(resumedNICoOpenAPITunnels)
		connectResumedNICoUI, dante_exec.DefaultExecMode = previousConnect, previousMode
	})
	return calls
}

func TestExecuteTasksResumeRestoresNICoUITransport(t *testing.T) {
	conf, deployed, ssh := resumeUIFixture(t)
	calls := useResumeUIConnection(t, ssh)
	conf.ReportDir = t.TempDir()
	conf.WorkflowName = "deploy-nico-rms-stratumsim"
	conf.Workflows = tasks.WorkflowMap{conf.WorkflowName: {{Name: "deploy-nico"}, {Name: "populate-mock-aifactory-data"}}}
	previousDeploy, previousPopulate := initFuncNames["deploy-nico"], initFuncNames["populate-mock-aifactory-data"]
	deployRuns, populateRuns := 0, 0
	initFuncNames["deploy-nico"] = func(tasks.WorkflowConfig) (tasks.Task, error) {
		return resultTask{name: "deploy-nico", run: func(tasks.WorkflowResults) (tasks.WorkflowResults, error) {
			deployRuns++
			return deployed, nil
		}}, nil
	}
	initFuncNames["populate-mock-aifactory-data"] = func(tasks.WorkflowConfig) (tasks.Task, error) {
		return resultTask{name: "populate-mock-aifactory-data", run: func(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
			populateRuns++
			if populateRuns == 1 {
				return r, fmt.Errorf("interrupted RMS workflow")
			}
			endpoints, err := resumedNICoEndpointPlan(conf, r)
			assert.NilError(t, err)
			assert.Equal(t, len(endpoints), 5)
			for _, endpoint := range endpoints {
				assert.NilError(t, resumedNICoEndpointReady(endpoint), "UI transport must be restored before the resumed RMS task")
			}
			return r, nil
		}}, nil
	}
	t.Cleanup(func() {
		initFuncNames["deploy-nico"], initFuncNames["populate-mock-aifactory-data"] = previousDeploy, previousPopulate
		stats.ResetProvider()
		_ = stats.RestoreSnapshot(nil)
	})
	_, err := executeTasks(conf.WorkflowName, conf)
	assert.ErrorContains(t, err, "failed to execute task populate-mock-aifactory-data")
	assert.Equal(t, *calls, 0)
	conf.Resume = true
	_, err = executeTasks(conf.WorkflowName, conf)
	assert.NilError(t, err)
	assert.Equal(t, deployRuns, 1)
	assert.Equal(t, populateRuns, 2)
	assert.Equal(t, *calls, 2)
	// Starting another process with a completed checkpoint still needs live UI
	// transports, even though there is no remaining task to recreate them.
	nico.StopRetainedEndpointTunnelCleanup(resumedNICoUITunnels)
	endpoints, err := resumedNICoEndpointPlan(conf, deployed)
	assert.NilError(t, err)
	assert.NilError(t, resumedNICoEndpointReady(endpoints[4]), "replacing the REST group must not close OpenAPI's SSH connection")
	nico.StopRetainedEndpointTunnelCleanup(resumedNICoOpenAPITunnels)
	_, err = executeTasks(conf.WorkflowName, conf)
	assert.NilError(t, err)
	assert.Equal(t, *calls, 4)
	assert.Equal(t, deployRuns, 1)
	assert.Equal(t, populateRuns, 2)
	endpoints, err = resumedNICoEndpointPlan(conf, deployed)
	assert.NilError(t, err)
	for _, endpoint := range endpoints {
		assert.NilError(t, resumedNICoEndpointReady(endpoint))
	}
}

func TestResumeNICoUIFromMachineFlowWithoutRESTResult(t *testing.T) {
	conf, results, ssh := resumeUIFixture(t)
	calls := useResumeUIConnection(t, ssh)
	results.DeployNico.DeployNicoRest = nil
	results.DeployNico.ExerciseNicoMachineFlow = &flowtypes.Result{Passed: true}
	assert.NilError(t, restoreResumedNICoUI(conf, results))
	assert.Equal(t, *calls, 2)
	endpoints, err := resumedNICoEndpointPlan(conf, results)
	assert.NilError(t, err)
	assert.Equal(t, len(endpoints), 5)
	for _, endpoint := range endpoints {
		assert.NilError(t, resumedNICoEndpointReady(endpoint))
	}
	assert.Assert(t, results.DeployNico.DeployNicoRest == nil, "reconnection must not invent deployment evidence")
	results.DeployNico.ExerciseNicoMachineFlow.Passed = false
	endpoints, err = resumedNICoEndpointPlan(conf, results)
	assert.NilError(t, err)
	assert.Equal(t, len(endpoints), 1, "failed flow does not prove local REST endpoints exist")
	results.DeployNico.ExerciseNicoMachineFlow.Passed = true
	conf.Tasks.DeployNico.ExerciseNicoMachineFlow.APIBaseURL = "https://external.example"
	endpoints, err = resumedNICoEndpointPlan(conf, results)
	assert.NilError(t, err)
	assert.Equal(t, len(endpoints), 1, "external REST does not prove local endpoints exist")
	conf.Tasks.DeployNico.ExerciseNicoMachineFlow.APIBaseURL = ""
	conf.Tasks.DeployNico.ExerciseNicoMachineFlow.APITokenURL = "https://external.example/token"
	endpoints, err = resumedNICoEndpointPlan(conf, results)
	assert.NilError(t, err)
	assert.Equal(t, len(endpoints), 1, "external authentication does not prove local Keycloak exists")
}

func TestResumeNICoUIRespectsDisabledAndUndeployedEndpoints(t *testing.T) {
	conf, results, ssh := resumeUIFixture(t)
	calls := useResumeUIConnection(t, ssh)
	disabled := false
	conf.Global.Visualizer.Enabled = &disabled
	assert.NilError(t, restoreResumedNICoUI(conf, results))
	assert.Equal(t, *calls, 0)
	enabled := true
	conf.Global.Visualizer.Enabled = &enabled
	conf.Global.Visualizer.TemporalProxy.Enabled = &disabled
	conf.Global.Visualizer.OpenAPIProxy.Enabled = &disabled
	conf.Global.Visualizer.NICoUI.KubernetesStatus = &disabled
	conf.Global.Visualizer.NICoRESTProxy.LocalHost = "127.0.0.2"
	endpoints, err := resumedNICoEndpointPlan(conf, results)
	assert.NilError(t, err)
	assert.Equal(t, len(endpoints), 2)
	assert.Equal(t, endpoints[0].LocalHost, "127.0.0.2")
	results.DeployNico.DeployNicoRest.KeycloakURL = ""
	endpoints, err = resumedNICoEndpointPlan(conf, results)
	assert.NilError(t, err)
	assert.Equal(t, len(endpoints), 1, "resume must not enable a Keycloak endpoint that deployment disabled")
	results.DeployNico.DeployNicoRest = nil
	assert.NilError(t, restoreResumedNICoUI(conf, results))
	assert.Equal(t, *calls, 0)
}

func TestResumeNICoUIFailureClosesOnlyNewListeners(t *testing.T) {
	conf, results, ssh := resumeUIFixture(t)
	useResumeUIConnection(t, ssh)
	delete(ssh.backends, fmt.Sprintf("127.0.0.1:%d", conf.Global.Visualizer.KeycloakProxy.RemotePort))
	err := restoreResumedNICoUI(conf, results)
	assert.ErrorContains(t, err, "NICo Keycloak proxy cannot reach existing upstream")
	assert.Assert(t, ssh.closed.Load())
	endpoints, err := resumedNICoEndpointPlan(conf, results)
	assert.NilError(t, err)
	assert.Assert(t, resumedNICoEndpointReady(endpoints[0]) != nil, "partial restoration must not leak an owned listener")
	for _, backend := range ssh.backends {
		response, err := http.Get("http://" + backend)
		assert.NilError(t, err, "existing remote services must remain running")
		assert.NilError(t, response.Body.Close())
	}
}

func TestResumeNICoUIPreservesExistingDeploymentOwnership(t *testing.T) {
	for _, healthy := range []bool{true, false} {
		t.Run(fmt.Sprintf("healthy=%t", healthy), func(t *testing.T) {
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			}))
			t.Cleanup(backend.Close)
			enabled := true
			port := backend.Listener.Addr().(*net.TCPAddr).Port
			conf := tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
				Enabled:       &enabled,
				NICoRESTProxy: tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalHost: "127.0.0.1", LocalPort: port},
			}}}
			results := tasks.WorkflowResults{DeployNico: &deploynico.Result{DeployNicoRest: &resttypes.Result{}}}
			calls := useResumeUIConnection(t, &resumedUIFakeSSH{})
			cleanupCalls := 0
			nico.RetainEndpointTunnelCleanup(resumedNICoUITunnels, func() {
				cleanupCalls++
				backend.Close() // Models deploy-nico-rest's remote-forward cleanup.
			})
			if !healthy {
				backend.Close()
			}
			err := restoreResumedNICoUI(conf, results)
			if healthy {
				assert.NilError(t, err)
				endpoints, err := resumedNICoEndpointPlan(conf, results)
				assert.NilError(t, err)
				assert.NilError(t, resumedNICoEndpointReady(endpoints[0]))
			} else {
				assert.ErrorContains(t, err, "restart DANTE")
			}
			assert.Equal(t, cleanupCalls, 0, "resume must not run the existing deployment's remote cleanup")
			assert.Equal(t, *calls, 0)
			assert.Assert(t, nico.HasRetainedEndpointTunnelCleanup(resumedNICoUITunnels))
		})
	}
}

func TestResumeNICoUIDryRunRecordsIntentWithoutTouchingLiveOwnership(t *testing.T) {
	var requests atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(backend.Close)
	enabled := true
	port := backend.Listener.Addr().(*net.TCPAddr).Port
	conf := tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
		Enabled:       &enabled,
		NICoRESTProxy: tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalHost: "127.0.0.1", LocalPort: port},
	}}}
	results := tasks.WorkflowResults{DeployNico: &deploynico.Result{DeployNicoRest: &resttypes.Result{}}}
	calls := useResumeUIConnection(t, &resumedUIFakeSSH{})
	cleanupCalls := 0
	nico.RetainEndpointTunnelCleanup(resumedNICoUITunnels, func() { cleanupCalls++; backend.Close() })
	previousRecordFile := dante_exec.DefaultRecordFile
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	t.Cleanup(func() { dante_exec.DefaultRecordFile = previousRecordFile })
	assert.NilError(t, restoreResumedNICoUI(conf, results))
	recorded, err := os.ReadFile(dante_exec.DefaultRecordFile)
	assert.NilError(t, err)
	assert.Assert(t, strings.Contains(string(recorded), "ssh local forward"))
	assert.Equal(t, requests.Load(), int32(0), "dry-run must not probe a live endpoint")
	assert.Equal(t, *calls, 0)
	assert.Equal(t, cleanupCalls, 0)
	assert.Assert(t, nico.HasRetainedEndpointTunnelCleanup(resumedNICoUITunnels))
}

func TestResumeWorkshopFleetRestoresEnabledEndpoints(t *testing.T) {
	conf, _, _ := resumeUIFixture(t)
	fleet := &factorytypes.Result{SiteID: "workshop-site", Registered: 6}
	results := tasks.WorkflowResults{DeployMirage: &mirage.Result{Fleet: fleet}}
	endpoints, err := resumedNICoEndpointPlan(conf, results)
	assert.NilError(t, err)
	assert.Equal(t, len(endpoints), 5)
	for _, e := range endpoints {
		assert.Equal(t, e.RemoteHost, "127.0.0.1")
	}
	fleet.Planned = true
	endpoints, err = resumedNICoEndpointPlan(conf, results)
	assert.NilError(t, err)
	assert.Equal(t, len(endpoints), 0)
}
