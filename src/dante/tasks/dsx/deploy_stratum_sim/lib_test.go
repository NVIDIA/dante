// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_stratum_sim

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_stratum_sim/types"
	"gotest.tools/v3/assert"
)

func TestStratumSIMProxyDefaultsArePrivate(t *testing.T) {
	conf := report_visualizer.NormalizeStratumSIMProxyConfig(tasks.VisualizerHTTPProxyConfig{})
	assert.Equal(t, conf.Path, "/proxy/stratumsim/")
	assert.Equal(t, conf.LocalHost, "127.0.0.1")
	assert.Equal(t, conf.LocalPort, 18089)
}

func TestDeployStratumSIMDryRunReturnsSharedEndpoints(t *testing.T) {
	previous := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = previous })
	enabled := true
	conf := tasks.WorkflowConfig{
		Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
			Enabled: &enabled, Port: 8888,
			StratumSIMProxy: tasks.VisualizerHTTPProxyConfig{Enabled: &enabled},
		}},
	}
	task := Task{workflowConf: conf, conf: types.Config{
		Image:     "spark-devtech2:5000/dante/stratumsim:v0.2.0-rc10-arm64",
		Namespace: "stratumsim", Name: "stratumsim", APIHost: "0.0.0.0",
		APIPort: 8088, WebTransportPort: 8089, DatabaseMode: "memory", RunAsUser: 10001,
		RegistryInsecure: &enabled, RemoteForwardPort: 18089, WaitTimeoutSeconds: 300,
	}}

	results, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Equal(t, results.DeployStratumSim.InClusterEndpoint, "http://stratumsim.stratumsim.svc.cluster.local:8088")
	assert.Equal(t, results.DeployStratumSim.PrivateEndpoint, "http://127.0.0.1:18089")
	assert.Equal(t, results.DeployStratumSim.URL, "http://127.0.0.1:8888/proxy/stratumsim/docs/")
	assert.NilError(t, nico.StopRetainedStratumSIMTunnel("127.0.0.1", 18089))
}
