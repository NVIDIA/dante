// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package stages

import (
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

// The factory consumes an existing NICo platform. Borrow its configured remote
// loopback endpoints without restarting shared platform forwards or workloads.
func FleetUIEndpoints(c tasks.WorkflowConfig) []tasks.VisualizerHTTPProxyConfig {
	v := c.Global.Visualizer
	if v.Enabled == nil || !*v.Enabled || v.NICoUI.Enabled == nil || !*v.NICoUI.Enabled {
		return nil
	}
	candidates := []tasks.VisualizerHTTPProxyConfig{
		report_visualizer.NormalizeNICoRESTProxyConfig(v.NICoRESTProxy),
		report_visualizer.NormalizeKeycloakProxyConfig(v.KeycloakProxy),
		report_visualizer.NormalizeOpenAPIProxyConfig(v.OpenAPIProxy),
		report_visualizer.NormalizeNICoKubernetesProxyConfig(v.NICoK8sProxy),
		report_visualizer.NormalizeTemporalProxyConfig(v.TemporalProxy),
	}
	var result []tasks.VisualizerHTTPProxyConfig
	for _, endpoint := range candidates {
		if endpoint.Enabled != nil && *endpoint.Enabled {
			result = append(result, endpoint)
		}
	}
	return result
}

func (t Fleet) retainUIForwards(client dantessh.Client, closeSSH func(), namespace string) (bool, error) {
	var forwards []*dantessh.LocalForward
	cleanup := func() {
		for _, forward := range forwards {
			_ = forward.Close()
		}
	}
	for _, endpoint := range FleetUIEndpoints(t.workflow) {
		address := net.JoinHostPort(endpoint.LocalHost, strconv.Itoa(endpoint.LocalPort))
		if existing, err := net.DialTimeout("tcp", address, 250*time.Millisecond); err == nil {
			_ = existing.Close()
			continue
		}
		forward, err := dantessh.StartLocalForwardUnlessSelfLoop(client, dantessh.LocalForwardRequest{LocalHost: endpoint.LocalHost, LocalPort: endpoint.LocalPort, RemoteHost: "127.0.0.1", RemotePort: endpoint.RemotePort}, t.workflow.SSH.IPAddress)
		if err != nil {
			cleanup()
			return false, fmt.Errorf("start workshop UI endpoint %s: %w", endpoint.Path, err)
		}
		if forward != nil {
			forwards = append(forwards, forward)
		}
	}
	if len(forwards) == 0 {
		return false, nil
	}
	nico.RetainEndpointTunnelCleanup("stratumsim-fleet-ui:"+namespace, func() { cleanup(); closeSSH() })
	return true, nil
}
