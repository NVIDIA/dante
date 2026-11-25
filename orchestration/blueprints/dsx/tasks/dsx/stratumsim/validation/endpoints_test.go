// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestStratumSIMUIRecoveryDryRunUsesClientsWithoutSSH(t *testing.T) {
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() {
		nico.StopRetainedEndpointTunnelCleanup("stratumsim-resume-ui")
		dante_exec.DefaultExecMode = ""
	})
	enabled := true
	proxy := tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalHost: "127.0.0.2", LocalPort: 28991}
	task := recovery{workflowConf: tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
		NICoRESTProxy: proxy, KeycloakProxy: proxy, TemporalProxy: proxy, NICoK8sProxy: proxy,
		NICoUI: tasks.VisualizerNICoUIConfig{Enabled: &enabled, KubernetesStatus: &enabled},
	}}}}
	assert.NilError(t, task.restoreStratumSIMUIForwards(nil, nico.NewRemoteClient(nil, "")))
}

func TestStratumSIMUIEndpointPlanUsesConfiguredPrivatePorts(t *testing.T) {
	enabled := true
	proxy := func(port int) tasks.VisualizerHTTPProxyConfig {
		return tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalHost: "127.0.0.2", LocalPort: port, RemotePort: port + 1000}
	}
	task := recovery{workflowConf: tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
		NICoRESTProxy: proxy(28388), KeycloakProxy: proxy(28082), TemporalProxy: proxy(28088), NICoK8sProxy: proxy(28004),
		NICoUI: tasks.VisualizerNICoUIConfig{Enabled: &enabled, KubernetesStatus: &enabled},
	}}}}
	endpoints := task.stratumSIMUIEndpointPlan()
	assert.Equal(t, len(endpoints), 4)
	assert.Equal(t, endpoints[0].port, 28388)
	assert.Equal(t, endpoints[0].remotePort, 29388)
	assert.Equal(t, endpoints[1].remotePort, 29082)
	assert.Equal(t, endpoints[2].remotePort, 29088)
	assert.Equal(t, endpoints[3].remotePort, 28004)
	for _, endpoint := range endpoints {
		assert.Equal(t, endpoint.host, "127.0.0.2")
	}
	enabled = false
	assert.Equal(t, len(task.stratumSIMUIEndpointPlan()), 0)
}
