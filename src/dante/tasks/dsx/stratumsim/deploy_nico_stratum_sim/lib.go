// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_stratum_sim

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"

	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	build_nico_images "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images/types"
	validate_nico_build_host "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/validate_nico_build_host/types"
	validate_nico_registry "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/validate_nico_registry/types"

	types "github.com/nvidia/dante/src/dante/tasks/dsx/stratumsim/deploy_nico_stratum_sim/types"
)

const (
	TaskName    = "deploy-nico-stratum-sim"
	Description = "Deploys one registry-backed StratumSIM instance in MicroK8s and establishes private DANTE access"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoStratumSim, workflowConf: c}, nil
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
	var dataset *stratumsim.StratumSIMDataset
	if t.conf.DatasetFile != "" {
		var err error
		dataset, err = stratumsim.ReadStratumSIMDataset(t.workflowConf.Global.WorkspaceDir, t.conf.DatasetFile)
		if err != nil {
			return r, err
		}
		for _, item := range dataset.Equipment {
			for _, protocol := range item.Protocols {
				if protocol.Port == t.conf.APIPort || protocol.Port == t.conf.WebTransportPort {
					return r, fmt.Errorf("dataset equipment %s conflicts with the StratumSIM control ports", item.Label)
				}
			}
		}
	}
	proxyImage, err := t.redfishProxyImage(r)
	if err != nil {
		return r, err
	}
	if err := stratumsim.StopRetainedStratumSIMTunnel(proxyConf.LocalHost, proxyConf.LocalPort); err != nil {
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
	client := stratumsim.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	image := t.conf.Image
	imageBuild := t.conf.Build
	imageBuild.ImageRegistry = t.conf.ImageRegistry.WithDefaults(t.workflowConf.ImageRegistryDefaults())
	if (t.conf.BuildImage != nil && *t.conf.BuildImage) || (image == "" && imageBuild.ImageRegistry.Enabled()) {
		built, err := imagebuild.PrepareStratumSim(nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)), t.conf.BuildImage, imageBuild)
		if err != nil {
			return r, err
		}
		image = built
	}
	pullSecrets, err := client.PrepareImagePullSecrets(image, t.conf.Namespace, t.workflowConf.NGC.APIKey, t.conf.ImagePullSecrets)
	if err != nil {
		return r, err
	}
	if proxyImage != "" && len(pullSecrets) == 0 {
		if err := client.CheckStratumSIMProxyImage(proxyImage, t.conf.RegistryInsecure != nil && *t.conf.RegistryInsecure); err != nil {
			return r, err
		}
	}
	request := stratumsim.StratumSIMRequest{
		Image: image, Namespace: t.conf.Namespace, Name: t.conf.Name,
		ImagePullSecrets: pullSecrets,
		APIHost:          t.conf.APIHost, APIPort: t.conf.APIPort, WebTransportPort: t.conf.WebTransportPort,
		EnableRedfish: dataset == nil && t.conf.RedfishEnabled != nil && *t.conf.RedfishEnabled,
		RedfishPort:   t.conf.RedfishPort, RedfishProxyImage: proxyImage,
		RedfishLabel: t.conf.RedfishLabel, RedfishType: t.conf.RedfishType,
		DatabaseMode: t.conf.DatabaseMode, RunAsUser: t.conf.RunAsUser,
		RegistryInsecure: t.conf.RegistryInsecure != nil && *t.conf.RegistryInsecure,
		TimeoutSeconds:   t.conf.WaitTimeoutSeconds,
	}
	if dataset != nil {
		request.DatasetSHA256 = dataset.SHA256
	}
	deployed, err := client.DeployStratumSIM(request)
	if err != nil {
		return r, err
	}
	forwardRequest := stratumsim.StratumSIMEndpointForwardRequest{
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
	if err := stratumsim.RetainStratumSIMTunnel(proxyConf.LocalHost, proxyConf.LocalPort, forward, closeSSH); err != nil {
		_ = client.StopStratumSIMEndpointForward(forwardRequest)
		return r, err
	}
	retained = true
	url := report_visualizer.StratumSIMProxyURL(t.workflowConf)
	log.LogLink(log.Link{Name: "StratumSIM API", URL: url, Description: "StratumSIM Swagger UI for the NICo simulation environment"})
	log.Notice("StratumSIM API is available through the DANTE Visualizer proxy", "url", url)
	r.DeployNicoStratumSim = &types.Result{
		Namespace: deployed.Namespace, Name: deployed.Name, Service: deployed.Service, Image: deployed.Image,
		InClusterEndpoint: deployed.InClusterEndpoint, RedfishEndpoint: deployed.RedfishEndpoint,
		RedfishProxyImage: deployed.RedfishProxyImage,
		RedfishLabel:      deployed.RedfishLabel, PrivateEndpoint: privateEndpoint,
		RemoteForwardPort: t.conf.RemoteForwardPort, URL: url,
	}
	if dataset != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(t.conf.WaitTimeoutSeconds)*time.Second)
		defer cancel()
		loaded, err := client.LoadStratumSIMDataset(ctx, privateEndpoint, dataset)
		loaded.SourceFile = t.conf.DatasetFile
		r.DeployNicoStratumSim.Dataset = &loaded
		if err != nil {
			return r, err
		}
		log.Notice("StratumSIM equipment dataset verified; protocol startup is separate", "sha256", dataset.SHA256, "equipment_count", len(dataset.Equipment), "rack_count", len(dataset.Racks), "reused", loaded.Reused)
	}
	return r, nil
}

func (t Task) redfishProxyImage(r tasks.WorkflowResults) (string, error) {
	var buildNicoImages *build_nico_images.Result
	var validateNicoRegistry *validate_nico_registry.Result
	var validateNicoBuildHost *validate_nico_build_host.Result
	if r.DeployNico != nil {
		buildNicoImages, validateNicoRegistry, validateNicoBuildHost = r.DeployNico.BuildNicoImages, r.DeployNico.ValidateNicoRegistry, r.DeployNico.ValidateNicoBuildHost
	}
	if t.conf.RedfishProxyImage == "" && buildNicoImages == nil && validateNicoRegistry != nil && validateNicoRegistry.Reachable && validateNicoBuildHost != nil && (t.conf.DatasetFile != "" || (t.conf.RedfishEnabled != nil && *t.conf.RedfishEnabled)) {
		return stratumsim.ResolveStratumSIMCachedRedfishProxyImage(validateNicoRegistry.Endpoint, validateNicoRegistry.VerifiedImages, validateNicoBuildHost.Architecture)
	}
	if t.conf.DatasetFile != "" && t.conf.RedfishProxyImage == "" && buildNicoImages == nil {
		// Standalone loading requires only the simulator image. Integration
		// separately requires a runtime image for its per-device router.
		return "", nil
	}
	if t.conf.DatasetFile == "" && (t.conf.RedfishEnabled == nil || !*t.conf.RedfishEnabled) {
		return "", nil
	}
	var registry, tag, architecture string
	if buildNicoImages != nil {
		registry, tag, architecture = buildNicoImages.Registry, buildNicoImages.Tag, buildNicoImages.Architecture
	}
	return stratumsim.ResolveStratumSIMRedfishProxyImage(t.conf.RedfishProxyImage, registry, tag, architecture)
}
