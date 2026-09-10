// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_stratum_sim

import (
	"fmt"
	"net"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_stratum_sim/types"
)

const (
	TaskName    = "deploy-stratum-sim"
	Description = "Deploys one registry-backed StratumSIM instance in MicroK8s and establishes private DANTE access"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployStratumSim, workflowConf: c}, nil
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
	proxyConf := report_visualizer.NormalizeStratumSIMProxyConfig(t.workflowConf.Global.Visualizer.StratumSIMProxy)
	if proxyConf.Enabled == nil || !*proxyConf.Enabled {
		return r, fmt.Errorf("%s requires global.visualizer.stratumsim_proxy.enabled: true", TaskName)
	}
	if proxyConf.LocalHost != "127.0.0.1" {
		return r, fmt.Errorf("%s requires the StratumSIM proxy local_host to be 127.0.0.1", TaskName)
	}
	if t.conf.RemoteForwardPort < 1 || t.conf.RemoteForwardPort > 65535 {
		return r, fmt.Errorf("StratumSIM remote forward port must be between 1 and 65535")
	}
	proxyImage, err := t.redfishProxyImage(r)
	if err != nil {
		return r, err
	}
	if err := nico.StopRetainedStratumSIMTunnel(proxyConf.LocalHost, proxyConf.LocalPort); err != nil {
		return r, fmt.Errorf("replace prior StratumSIM SSH forward: %w", err)
	}

	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	retained := false
	defer func() {
		if !retained {
			closeSSH()
		}
	}()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	deployed, err := client.DeployStratumSIM(nico.StratumSIMRequest{
		Image: t.conf.Image, Namespace: t.conf.Namespace, Name: t.conf.Name,
		APIHost: t.conf.APIHost, APIPort: t.conf.APIPort, WebTransportPort: t.conf.WebTransportPort,
		EnableRedfish: t.conf.RedfishEnabled != nil && *t.conf.RedfishEnabled,
		RedfishPort:   t.conf.RedfishPort, RedfishProxyImage: proxyImage,
		RedfishLabel: t.conf.RedfishLabel, RedfishType: t.conf.RedfishType,
		DatabaseMode: t.conf.DatabaseMode, RunAsUser: t.conf.RunAsUser,
		RegistryInsecure: t.conf.RegistryInsecure != nil && *t.conf.RegistryInsecure,
		TimeoutSeconds:   t.conf.WaitTimeoutSeconds,
	})
	if err != nil {
		return r, err
	}
	forwardRequest := nico.StratumSIMEndpointForwardRequest{
		Namespace: deployed.Namespace, Service: deployed.Service,
		LocalPort: t.conf.RemoteForwardPort, ServicePort: t.conf.APIPort,
	}
	if err := client.StartStratumSIMEndpointForward(forwardRequest); err != nil {
		return r, err
	}
	forward, err := dante_ssh.StartLocalForwardUnlessSelfLoop(sshClient, dante_ssh.LocalForwardRequest{
		LocalHost: proxyConf.LocalHost, LocalPort: proxyConf.LocalPort,
		RemoteHost: "127.0.0.1", RemotePort: t.conf.RemoteForwardPort,
	}, t.workflowConf.SSH.IPAddress)
	if err != nil {
		_ = client.StopStratumSIMEndpointForward(forwardRequest)
		return r, fmt.Errorf("start StratumSIM SSH forward: %w", err)
	}
	privateEndpoint := "http://" + net.JoinHostPort(proxyConf.LocalHost, fmt.Sprint(proxyConf.LocalPort))
	if err := client.CheckStratumSIMHealth(privateEndpoint, 15*time.Second); err != nil {
		if forward != nil {
			_ = forward.Close()
		}
		_ = client.StopStratumSIMEndpointForward(forwardRequest)
		return r, err
	}
	if err := nico.RetainStratumSIMTunnel(proxyConf.LocalHost, proxyConf.LocalPort, forward, closeSSH); err != nil {
		_ = client.StopStratumSIMEndpointForward(forwardRequest)
		return r, err
	}
	retained = true
	url := report_visualizer.StratumSIMProxyURL(t.workflowConf)
	log.LogLink(log.Link{Name: "StratumSIM API", URL: url, Description: "StratumSIM Swagger UI for the NICo simulation environment"})
	log.Notice("StratumSIM API is available through the DANTE Visualizer proxy", "url", url)
	r.DeployStratumSim = &types.Result{
		Namespace: deployed.Namespace, Name: deployed.Name, Service: deployed.Service, Image: deployed.Image,
		InClusterEndpoint: deployed.InClusterEndpoint, RedfishEndpoint: deployed.RedfishEndpoint,
		RedfishProxyImage: deployed.RedfishProxyImage,
		RedfishLabel:      deployed.RedfishLabel, PrivateEndpoint: privateEndpoint,
		RemoteForwardPort: t.conf.RemoteForwardPort, URL: url,
	}
	return r, nil
}

func (t Task) redfishProxyImage(r tasks.WorkflowResults) (string, error) {
	if t.conf.RedfishEnabled == nil || !*t.conf.RedfishEnabled {
		return "", nil
	}
	var registry, tag, architecture string
	if build := r.BuildNicoImages; build != nil {
		registry, tag, architecture = build.Registry, build.Tag, build.Architecture
	}
	return nico.ResolveStratumSIMRedfishProxyImage(t.conf.RedfishProxyImage, registry, tag, architecture)
}
