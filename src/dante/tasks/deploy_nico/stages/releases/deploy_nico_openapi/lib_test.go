// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_openapi

import (
	"encoding/json"
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_openapi/types"
	"gotest.tools/v3/assert"
)

func TestNICoOpenAPIForwardRequestUsesConfiguredPorts(t *testing.T) {
	enabled := true
	req := nicoOpenAPIForwardRequest(
		tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalHost: "127.0.0.1", LocalPort: 8091},
		types.Config{RemoteHost: "127.0.0.1", RemotePort: 8091},
	)

	assert.Equal(t, req.LocalHost, "127.0.0.1")
	assert.Equal(t, req.LocalPort, 8091)
	assert.Equal(t, req.RemoteHost, "127.0.0.1")
	assert.Equal(t, req.RemotePort, 8091)
}

func TestDeployNicoOpenAPIDryRunPublishesMacURL(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	log.SetTaskContext(stageName, 0)
	enabled := true
	task := stage{
		workflowConf: tasks.WorkflowConfig{Global: tasks.GlobalConfig{Visualizer: tasks.VisualizerConfig{
			Enabled: &enabled,
			Host:    "0.0.0.0",
			Port:    8888,
			OpenAPIProxy: tasks.VisualizerHTTPProxyConfig{
				Enabled: &enabled, LocalHost: "127.0.0.1", LocalPort: 8091,
			},
		}}},
		conf: types.Config{
			SourcePath: "/srv/nico", ContainerName: "dante-nico-openapi-spark1",
			RemoteHost: "127.0.0.1", RemotePort: 8091,
		},
	}

	result := &stages.Results{}

	err := task.run(result)
	assert.NilError(t, err)
	assert.Assert(t, result.DeployNicoOpenapi != nil)
	assert.Equal(t, result.DeployNicoOpenapi.URL, "http://127.0.0.1:8888/proxy/nico-openapi/")
	assert.Equal(t, result.DeployNicoOpenapi.ContainerName, "dante-nico-openapi-spark1")

	var report map[string]log.TaskLog
	assert.NilError(t, json.Unmarshal([]byte(log.GetReport()), &report))
	assert.Assert(t, containsOpenAPILink(report["global"].Links, result.DeployNicoOpenapi.URL))
}

func containsOpenAPILink(links []log.Link, wantURL string) bool {
	for _, link := range links {
		if link.Name == "NICo OpenAPI" && link.URL == wantURL {
			return true
		}
	}
	return false
}
