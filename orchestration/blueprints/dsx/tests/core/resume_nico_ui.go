// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/dsx/deploy_mirage/stages"
)

const (
	resumedNICoUITunnels      = "nico-ui"
	resumedNICoOpenAPITunnels = "nico-openapi"
)

var connectResumedNICoUI = connection.Connect

type resumedNICoEndpoint struct {
	name string
	dante_ssh.LocalForwardRequest
}

// Checkpoints contain deployment results, but cannot preserve the listeners
// and SSH connections owned by the previous DANTE process. Reattach only the
// enabled proxies for deployed services; never replay deployment operations.
func restoreResumedNICoUI(conf tasks.WorkflowConfig, results tasks.WorkflowResults) error {
	endpoints, err := resumedNICoEndpointPlan(conf, results)
	if err != nil || len(endpoints) == 0 {
		return err
	}
	groups := map[string][]resumedNICoEndpoint{}
	for _, endpoint := range endpoints {
		key := resumedNICoUITunnels
		if endpoint.name == "NICo OpenAPI" {
			key = resumedNICoOpenAPITunnels
		}
		groups[key] = append(groups[key], endpoint)
	}
	var restored []string
	for _, key := range []string{resumedNICoUITunnels, resumedNICoOpenAPITunnels} {
		if len(groups[key]) == 0 {
			continue
		}
		created, err := restoreResumedNICoEndpointGroup(conf, key, groups[key])
		if err != nil {
			for _, retained := range restored {
				nico.StopRetainedEndpointTunnelCleanup(retained)
			}
			return err
		}
		if created {
			restored = append(restored, key)
		}
	}
	return nil
}

func restoreResumedNICoEndpointGroup(conf tasks.WorkflowConfig, key string, endpoints []resumedNICoEndpoint) (bool, error) {
	if dante_exec.DefaultExecMode == "dry-run" {
		// Record intent through the SSH client's dry-run support without probing,
		// replacing retained ownership, or opening a real SSH connection.
		for _, endpoint := range endpoints {
			request := endpoint.LocalForwardRequest
			request.DryRun = true
			forward, err := dante_ssh.StartLocalForward(nil, request)
			if err != nil {
				return false, fmt.Errorf("record resumed %s SSH forward: %w", endpoint.name, err)
			}
			_ = forward.Close()
		}
		return false, nil
	}
	missing := make([]resumedNICoEndpoint, 0, len(endpoints))
	for _, endpoint := range endpoints {
		if resumedNICoEndpointReady(endpoint) != nil {
			missing = append(missing, endpoint)
		}
	}
	if len(missing) == 0 {
		return false, nil
	}
	// In-process resume may still have the normal deployment's retained group.
	// Replacing that group invokes a cleanup that can stop remote helpers too.
	// Preserve its ownership and require a new process if it is unhealthy.
	if nico.HasRetainedEndpointTunnelCleanup(key) {
		return false, fmt.Errorf("existing %s connections are unavailable; restart DANTE to restore them without stopping managed-host services", key)
	}
	sshClient, closeSSH, err := connectResumedNICoUI(conf.SSH, conf.Global.WorkspaceDir, "restore-nico-ui")
	if err != nil {
		return false, err
	}
	forwards := make([]*dante_ssh.LocalForward, 0, len(missing))
	cleanup := func() {
		for _, forward := range forwards {
			_ = forward.Close()
		}
		closeSSH()
	}
	for _, endpoint := range missing {
		forward, err := dante_ssh.StartLocalForwardUnlessSelfLoop(sshClient, endpoint.LocalForwardRequest, conf.SSH.IPAddress)
		if err != nil {
			cleanup()
			return false, fmt.Errorf("restore %s SSH forward: %w", endpoint.name, err)
		}
		if forward != nil {
			forwards = append(forwards, forward)
		}
		if err := resumedNICoEndpointReady(endpoint); err != nil {
			cleanup()
			return false, fmt.Errorf("restored %s proxy cannot reach existing upstream %s: %w", endpoint.name, net.JoinHostPort(endpoint.RemoteHost, strconv.Itoa(endpoint.RemotePort)), err)
		}
	}
	nico.RetainEndpointTunnelCleanup(key, cleanup)
	log.Notice("Restored NICo Visualizer connections from workflow checkpoint", "endpoints", len(missing))
	return true, nil
}

func resumedNICoEndpointPlan(conf tasks.WorkflowConfig, results tasks.WorkflowResults) ([]resumedNICoEndpoint, error) {
	endpoints, err := resumedPlatformEndpointPlan(conf, results)
	if err != nil {
		return nil, err
	}
	if results.DeployMirage == nil {
		return endpoints, nil
	}
	fleet := results.DeployMirage.Fleet
	if fleet == nil || fleet.Planned || fleet.Registered == 0 || fleet.SiteID == "" {
		return endpoints, nil
	}
	for _, proxy := range stages.FleetUIEndpoints(conf) {
		// Keep the deployed platform's recorded upstream when both tasks used the same listener.
		if slices.ContainsFunc(endpoints, func(e resumedNICoEndpoint) bool {
			return e.LocalHost == proxy.LocalHost && e.LocalPort == proxy.LocalPort
		}) {
			continue
		}
		endpoints = append(endpoints, resumedNICoEndpoint{name: proxy.Path, LocalForwardRequest: dante_ssh.LocalForwardRequest{
			LocalHost: proxy.LocalHost, LocalPort: proxy.LocalPort, RemoteHost: "127.0.0.1", RemotePort: proxy.RemotePort,
		}})
	}
	return endpoints, nil
}

func resumedPlatformEndpointPlan(conf tasks.WorkflowConfig, results tasks.WorkflowResults) ([]resumedNICoEndpoint, error) {
	v := conf.Global.Visualizer
	if v.Enabled == nil || !*v.Enabled || results.DeployNico == nil {
		return nil, nil
	}
	endpoints := make([]resumedNICoEndpoint, 0, 5)
	add := func(name string, proxy tasks.VisualizerHTTPProxyConfig, remoteHost string, remotePort int) {
		if proxy.Enabled != nil && *proxy.Enabled {
			endpoints = append(endpoints, resumedNICoEndpoint{name: name, LocalForwardRequest: dante_ssh.LocalForwardRequest{
				LocalHost: proxy.LocalHost, LocalPort: proxy.LocalPort, RemoteHost: remoteHost, RemotePort: remotePort,
			}})
		}
	}
	deployed := results.DeployNico.DeployNicoRest
	// A failed orchestrator invocation is not a completed workflow boundary.
	// A later invocation can skip its already-installed REST release, leaving
	// no REST result in the checkpoint. A successful machine flow using the
	// default private endpoints also proves that REST and Keycloak exist.
	// Only reconnect existing services; never recreate deployment results or
	// remote helpers. Explicit external API endpoints do not prove local ones.
	flow := results.DeployNico.ExerciseNicoMachineFlow
	flowConfig := conf.Tasks.DeployNico.ExerciseNicoMachineFlow
	ui := report_visualizer.NormalizeNICoUIConfig(v.NICoUI)
	flowEndpoints := deployed == nil && flow != nil && flow.Passed &&
		ui.Enabled != nil && *ui.Enabled &&
		strings.TrimSpace(flowConfig.APIBaseURL) == "" && strings.TrimSpace(flowConfig.APITokenURL) == ""
	if deployed != nil || flowEndpoints {
		for _, endpoint := range []struct {
			name  string
			proxy tasks.VisualizerHTTPProxyConfig
		}{
			{"NICo REST", report_visualizer.NormalizeNICoRESTProxyConfig(v.NICoRESTProxy)},
			{"NICo Keycloak", report_visualizer.NormalizeKeycloakProxyConfig(v.KeycloakProxy)},
			{"NICo Temporal", report_visualizer.NormalizeTemporalProxyConfig(v.TemporalProxy)},
		} {
			// This result is written only when the deployed stage actually enabled
			// Keycloak forwarding, including any workflow invocation overrides.
			if endpoint.name == "NICo Keycloak" && deployed != nil && deployed.KeycloakURL == "" {
				continue
			}
			add(endpoint.name, endpoint.proxy, "127.0.0.1", endpoint.proxy.RemotePort)
		}
		if ui.Enabled != nil && *ui.Enabled && ui.KubernetesStatus != nil && *ui.KubernetesStatus {
			proxy := report_visualizer.NormalizeNICoKubernetesProxyConfig(v.NICoK8sProxy)
			// deploy-nico-rest binds the managed-host status proxy to LocalPort.
			add("NICo Kubernetes status", proxy, "127.0.0.1", proxy.LocalPort)
		}
	}
	if deployed := results.DeployNico.DeployNicoOpenapi; deployed != nil && v.OpenAPIProxy.Enabled != nil && *v.OpenAPIProxy.Enabled {
		proxy := report_visualizer.NormalizeOpenAPIProxyConfig(v.OpenAPIProxy)
		// Its remote port belongs to deploy-nico-openapi, not the generic proxy
		// defaults. Prefer the endpoint captured by the original deployment.
		remoteHost, remotePort := conf.Tasks.DeployNico.DeployNicoOpenapi.RemoteHost, conf.Tasks.DeployNico.DeployNicoOpenapi.RemotePort
		if deployed.RemoteEndpoint != "" {
			endpoint, err := url.Parse(deployed.RemoteEndpoint)
			if err != nil {
				return nil, fmt.Errorf("restore NICo OpenAPI endpoint: %w", err)
			}
			remoteHost = endpoint.Hostname()
			remotePort, err = strconv.Atoi(endpoint.Port())
			if err != nil || remoteHost == "" || remotePort < 1 || remotePort > 65535 {
				return nil, fmt.Errorf("checkpointed NICo OpenAPI endpoint must include a host and valid port")
			}
		}
		if remoteHost == "" {
			remoteHost = "127.0.0.1"
		}
		if remotePort == 0 {
			remotePort = 8091
		}
		add("NICo OpenAPI", proxy, remoteHost, remotePort)
	}
	return endpoints, nil
}

func resumedNICoEndpointReady(endpoint resumedNICoEndpoint) error {
	// All these services speak HTTP but do not share a health path. Even a
	// root-path 401/404 proves the upstream answered; a TCP listener alone does
	// not prove that an SSH tunnel can reach its remote service.
	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Head("http://" + net.JoinHostPort(endpoint.LocalHost, strconv.Itoa(endpoint.LocalPort)) + "/")
	if err != nil {
		return err
	}
	return response.Body.Close()
}
