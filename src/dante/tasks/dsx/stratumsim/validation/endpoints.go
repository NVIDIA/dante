// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

// Called only after restoring a checkpointed StratumSIM deployment. A resumed
// runner has no process-local tunnels from the earlier deployment tasks.
func (t recovery) restoreStratumSIMUIForwards(sshClient dante_ssh.Client, client nico.Client) error {
	endpoints := t.stratumSIMUIEndpointPlan()
	missing := make([]lifecycleLocalEndpoint, 0, len(endpoints))
	for _, endpoint := range endpoints {
		if !tcpEndpointReachable(endpoint.host, endpoint.port) {
			missing = append(missing, endpoint)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	request := t.endpointForwardRequest()
	if err := client.StartRESTEndpointForwards(request); err != nil {
		return fmt.Errorf("restore StratumSIM UI endpoints: %w", err)
	}
	forwards := make([]*dante_ssh.LocalForward, 0, len(missing))
	cleanup := func() {
		for _, forward := range forwards {
			_ = forward.Close()
		}
		client.StopRESTEndpointForwardSupervision()
	}
	for _, endpoint := range missing {
		if endpoint.name == "NICo Kubernetes status" {
			proxy := client.KubernetesStatusProxy(nico.KubernetesStatusProxyRequest{Port: endpoint.remotePort})
			if err := proxy.StartProxy(); err != nil {
				cleanup()
				return fmt.Errorf("restore StratumSIM UI Kubernetes proxy: %w", err)
			}
		}
		forward, err := dante_ssh.StartLocalForwardUnlessSelfLoop(sshClient, dante_ssh.LocalForwardRequest{
			LocalHost: endpoint.host, LocalPort: endpoint.port,
			RemoteHost: "127.0.0.1", RemotePort: endpoint.remotePort,
		}, t.workflowConf.SSH.IPAddress)
		if err != nil {
			cleanup()
			return fmt.Errorf("restore StratumSIM UI %s forward: %w", endpoint.name, err)
		}
		if forward != nil {
			forwards = append(forwards, forward)
		}
	}
	// The StratumSIM tunnel retains the shared SSH connection. Keep these
	// additional local listeners alive after validation, not just during it.
	nico.RetainEndpointTunnelCleanup("stratumsim-resume-ui", cleanup)
	return nil
}

func (t recovery) stratumSIMUIEndpointPlan() []lifecycleLocalEndpoint {
	visualizer := t.workflowConf.Global.Visualizer
	endpoints := make([]lifecycleLocalEndpoint, 0, 4)
	add := func(name string, proxy tasks.VisualizerHTTPProxyConfig) {
		if proxy.Enabled != nil && *proxy.Enabled {
			endpoints = append(endpoints, lifecycleLocalEndpoint{name: name, host: proxy.LocalHost, port: proxy.LocalPort, remotePort: proxy.RemotePort})
		}
	}
	add("NICo REST", report_visualizer.NormalizeNICoRESTProxyConfig(visualizer.NICoRESTProxy))
	add("NICo Keycloak", report_visualizer.NormalizeKeycloakProxyConfig(visualizer.KeycloakProxy))
	add("NICo Temporal", report_visualizer.NormalizeTemporalProxyConfig(visualizer.TemporalProxy))
	ui := report_visualizer.NormalizeNICoUIConfig(visualizer.NICoUI)
	if ui.Enabled != nil && *ui.Enabled && ui.KubernetesStatus != nil && *ui.KubernetesStatus {
		proxy := report_visualizer.NormalizeNICoKubernetesProxyConfig(visualizer.NICoK8sProxy)
		// The restricted remote status proxy uses the configured local port,
		// matching deploy-nico-rest's ownership contract.
		proxy.RemotePort = proxy.LocalPort
		add("NICo Kubernetes status", proxy)
	}
	return endpoints
}
