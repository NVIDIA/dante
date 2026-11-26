// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package validation is the optional validation hook for checkpointed simulator
// workflows. It has no effect when no simulator deployment exists in results.
package validation

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

type recovery struct{ workflowConf tasks.WorkflowConfig }

func CheckReport(r tasks.WorkflowResults) error {
	if r.DeployNicoStratumSim == nil || r.DeployNicoStratumSim.Dataset == nil {
		return nil
	}
	var report *dataset.Compatibility
	if r.IntegrateNicoStratumSim != nil {
		report = r.IntegrateNicoStratumSim.Dataset
	}
	return stratumsim.ValidateStratumSIMDatasetEnrollment(report)
}

func ScopeLifecycleRequest(request nico.LifecycleRequest, r tasks.WorkflowResults) nico.LifecycleRequest {
	if r.IntegrateNicoStratumSim != nil {
		request.ExpectedMachineID = strings.TrimSpace(r.IntegrateNicoStratumSim.MachineID)
	}
	return request
}

func Restore(conf tasks.WorkflowConfig, r tasks.WorkflowResults, ssh dante_ssh.Client, closeSSH func()) (bool, error) {
	return (recovery{conf}).ensureStratumSIMProxyTunnel(r, ssh, stratumsim.NewRemoteClient(ssh, conf.GetKubeConfig(r)), closeSSH)
}

type lifecycleLocalEndpoint struct {
	name, host       string
	port, remotePort int
}

func tcpEndpointReachable(host string, port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, fmt.Sprint(port)), 250*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}
func (t recovery) endpointForwardRequest() nico.RESTEndpointForwardRequest {
	v := t.workflowConf.Global.Visualizer
	rest := report_visualizer.NormalizeNICoRESTProxyConfig(v.NICoRESTProxy)
	temporal := report_visualizer.NormalizeTemporalProxyConfig(v.TemporalProxy)
	keycloak := report_visualizer.NormalizeKeycloakProxyConfig(v.KeycloakProxy)
	return nico.RESTEndpointForwardRequest{RESTPort: rest.RemotePort, TemporalPort: temporal.RemotePort, KeycloakPort: keycloak.RemotePort, KeycloakEnabled: true}
}
