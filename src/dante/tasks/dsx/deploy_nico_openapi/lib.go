// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_openapi

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_openapi/types"
)

const (
	TaskName    = "deploy-nico-openapi"
	Description = "Serves the NICo REST OpenAPI specification with stateless browser mocks from a remote Swagger UI container and opens a Dante-owned SSH forward"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoOpenapi, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	if t.workflowConf.Global.Visualizer.Enabled != nil && !*t.workflowConf.Global.Visualizer.Enabled {
		return r, fmt.Errorf("%s requires the DANTE Visualizer to be enabled", TaskName)
	}
	proxyConf := report_visualizer.NormalizeOpenAPIProxyConfig(t.workflowConf.Global.Visualizer.OpenAPIProxy)
	if proxyConf.Enabled == nil || !*proxyConf.Enabled {
		return r, fmt.Errorf("%s requires global.visualizer.openapi_proxy.enabled: true", TaskName)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	deployed, err := client.DeployOpenAPI(nico.OpenAPIRequest{
		SourcePath: t.conf.SourcePath, SpecPath: t.conf.SpecPath,
		ContainerName: t.conf.ContainerName, Image: t.conf.Image,
		BindHost: t.conf.RemoteHost, Port: t.conf.RemotePort,
	})
	if err != nil {
		closeSSH()
		return r, err
	}

	clientFactory := func() (dante_ssh.Client, error) {
		reconnected, _, reconnectErr := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName+"-forward-reconnect")
		return reconnected, reconnectErr
	}
	forward, err := dante_ssh.StartLocalForward(sshClient, nicoOpenAPIForwardRequest(proxyConf, t.conf, clientFactory))
	if err != nil {
		_, _ = client.DestroyOpenAPI(deployed.ContainerName)
		closeSSH()
		return r, fmt.Errorf("start NICo OpenAPI SSH forward: %w", err)
	}
	_ = forward // The forward intentionally owns the SSH client until the Dante process exits.
	proxyURL := report_visualizer.OpenAPIProxyURL(t.workflowConf)
	log.Notice("NICo OpenAPI UI is available through the DANTE Visualizer proxy", "url", proxyURL)
	log.LogLink(log.Link{
		Name:        "NICo OpenAPI",
		URL:         proxyURL,
		Description: "Swagger UI Mock Mode for the NICo REST OpenAPI specification",
	})
	r.DeployNicoOpenapi = &types.Result{
		ContainerName:  deployed.ContainerName,
		RemoteEndpoint: deployed.Endpoint,
		URL:            proxyURL,
		SpecPath:       deployed.SpecPath,
	}
	return r, nil
}

func nicoOpenAPIForwardRequest(proxyConf tasks.VisualizerHTTPProxyConfig, conf types.Config, clientFactory func() (dante_ssh.Client, error)) dante_ssh.LocalForwardRequest {
	return dante_ssh.LocalForwardRequest{
		LocalHost: proxyConf.LocalHost, LocalPort: proxyConf.LocalPort,
		RemoteHost: conf.RemoteHost, RemotePort: conf.RemotePort,
		ClientFactory: clientFactory,
	}
}
