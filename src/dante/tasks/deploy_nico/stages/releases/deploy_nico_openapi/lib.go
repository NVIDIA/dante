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
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_openapi/types"
)

const (
	stageName = "deploy-nico-openapi"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the deploy-nico-openapi stage: Serves the NICo REST OpenAPI
// specification with stateless browser mocks from a remote Swagger UI
// container and opens a Dante-owned SSH forward. It records its result on
// prior.DeployNicoOpenapi so later stages can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DeployNicoOpenapi, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	if t.workflowConf.Global.Visualizer.Enabled != nil && !*t.workflowConf.Global.Visualizer.Enabled {
		return fmt.Errorf("%s requires the DANTE Visualizer to be enabled", stageName)
	}
	proxyConf := report_visualizer.NormalizeOpenAPIProxyConfig(t.workflowConf.Global.Visualizer.OpenAPIProxy)
	if proxyConf.Enabled == nil || !*proxyConf.Enabled {
		return fmt.Errorf("%s requires global.visualizer.openapi_proxy.enabled: true", stageName)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow)).WithRuntimeImages(t.workflowConf.Global.RuntimeImages)
	nico.StopRetainedEndpointTunnelCleanup("nico-openapi")
	deployed, err := client.DeployOpenAPI(nico.OpenAPIRequest{
		SourcePath: t.conf.SourcePath, SpecPath: t.conf.SpecPath,
		ContainerName: t.conf.ContainerName, Image: t.conf.Image,
		BindHost: t.conf.RemoteHost, Port: t.conf.RemotePort,
	})
	if err != nil {
		closeSSH()
		return err
	}

	forward, err := dante_ssh.StartLocalForwardUnlessSelfLoop(
		sshClient, nicoOpenAPIForwardRequest(proxyConf, t.conf), t.workflowConf.SSH.IPAddress)
	if err != nil {
		_, _ = client.DestroyOpenAPI(deployed.ContainerName)
		closeSSH()
		return fmt.Errorf("start NICo OpenAPI SSH forward: %w", err)
	}
	if forward == nil {
		closeSSH()
	} else {
		nico.RetainEndpointTunnelCleanup("nico-openapi", func() {
			_ = forward.Close()
			closeSSH()
		})
	}
	proxyURL := report_visualizer.OpenAPIProxyURL(t.workflowConf)
	log.Notice("NICo OpenAPI UI is available through the DANTE Visualizer proxy", "url", proxyURL)
	log.LogLink(log.Link{
		Name:        "NICo OpenAPI",
		URL:         proxyURL,
		Description: "Swagger UI Mock Mode for the NICo REST OpenAPI specification",
	})
	prior.DeployNicoOpenapi = &types.Result{
		ContainerName:  deployed.ContainerName,
		RemoteEndpoint: deployed.Endpoint,
		URL:            proxyURL,
		SpecPath:       deployed.SpecPath,
	}
	return nil
}

func nicoOpenAPIForwardRequest(proxyConf tasks.VisualizerHTTPProxyConfig, conf types.Config) dante_ssh.LocalForwardRequest {
	return dante_ssh.LocalForwardRequest{
		LocalHost: proxyConf.LocalHost, LocalPort: proxyConf.LocalPort,
		RemoteHost: conf.RemoteHost, RemotePort: conf.RemotePort,
	}
}
