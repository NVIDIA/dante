// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validation

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"

	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

func (t recovery) ensureStratumSIMProxyTunnel(r tasks.WorkflowResults, sshClient dante_ssh.Client, client stratumsim.Client, closeSSH func()) (bool, error) {
	if r.DeployNicoStratumSim == nil || strings.TrimSpace(r.DeployNicoStratumSim.InClusterEndpoint) == "" {
		return false, nil
	}
	proxy := report_visualizer.NormalizeStratumSIMProxyConfig(t.workflowConf.Global.Visualizer.StratumSIMProxy)
	if proxy.Enabled == nil || !*proxy.Enabled {
		return false, nil
	}
	endpoint, err := url.Parse(r.DeployNicoStratumSim.InClusterEndpoint)
	if err != nil {
		return false, fmt.Errorf("restore StratumSIM proxy after resume: parse in-cluster endpoint: %w", err)
	}
	servicePort, err := strconv.Atoi(endpoint.Port())
	if err != nil || servicePort < 1 || servicePort > 65535 {
		return false, fmt.Errorf("restore StratumSIM proxy after resume: in-cluster endpoint must include a valid port")
	}
	remotePort := r.DeployNicoStratumSim.RemoteForwardPort
	if remotePort == 0 {
		remotePort = proxy.LocalPort
	}
	request := stratumsim.StratumSIMEndpointForwardRequest{
		Namespace: r.DeployNicoStratumSim.Namespace, Service: r.DeployNicoStratumSim.Service,
		LocalPort: remotePort, ServicePort: servicePort,
	}
	nico.StopRetainedEndpointTunnelCleanup("stratumsim-resume-ui")
	if err := stratumsim.StopRetainedStratumSIMTunnel(proxy.LocalHost, proxy.LocalPort); err != nil {
		return false, fmt.Errorf("restore StratumSIM proxy after resume: %w", err)
	}
	if err := client.StartStratumSIMEndpointForward(request); err != nil {
		return false, fmt.Errorf("restore StratumSIM proxy after resume: %w", err)
	}
	forward, err := dante_ssh.StartLocalForwardUnlessSelfLoop(sshClient, dante_ssh.LocalForwardRequest{
		LocalHost: proxy.LocalHost, LocalPort: proxy.LocalPort,
		RemoteHost: "127.0.0.1", RemotePort: remotePort,
	}, t.workflowConf.SSH.IPAddress)
	if err != nil {
		_ = client.StopStratumSIMEndpointForward(request)
		return false, fmt.Errorf("restore StratumSIM proxy after resume: start local SSH forward: %w", err)
	}
	privateEndpoint := "http://" + net.JoinHostPort(proxy.LocalHost, strconv.Itoa(proxy.LocalPort))
	if err := client.CheckStratumSIMHealth(privateEndpoint, 15*time.Second); err != nil {
		if forward != nil {
			_ = forward.Close()
		}
		_ = client.StopStratumSIMEndpointForward(request)
		return false, fmt.Errorf("restore StratumSIM proxy after resume: %w", err)
	}
	if err := stratumsim.RetainStratumSIMTunnel(proxy.LocalHost, proxy.LocalPort, forward, closeSSH); err != nil {
		_ = client.StopStratumSIMEndpointForward(request)
		return false, fmt.Errorf("restore StratumSIM proxy after resume: %w", err)
	}
	return true, t.restoreStratumSIMUIForwards(sshClient, client.Client)
}
