// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_openapi

import (
	"encoding/json"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_openapi/types"
	"gotest.tools/v3/assert"
)

func TestNICoOpenAPIForwardRequestEnablesContinuousSSHReconnect(t *testing.T) {
	enabled := true
	clientFactory := func() (dante_ssh.Client, error) { return nil, nil }
	req := nicoOpenAPIForwardRequest(
		tasks.VisualizerHTTPProxyConfig{Enabled: &enabled, LocalHost: "127.0.0.1", LocalPort: 8091},
		types.Config{RemoteHost: "127.0.0.1", RemotePort: 8091},
		clientFactory,
	)

	assert.Equal(t, req.LocalHost, "127.0.0.1")
	assert.Equal(t, req.LocalPort, 8091)
	assert.Equal(t, req.RemoteHost, "127.0.0.1")
	assert.Equal(t, req.RemotePort, 8091)
	assert.Assert(t, req.ClientFactory != nil)
}

func TestDeployNicoOpenAPIDryRunPublishesMacURL(t *testing.T) {
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = "" })
	log.SetTaskContext(TaskName, 0)
	enabled := true
	task := Task{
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

	result, err := task.Run(tasks.WorkflowResults{})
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
