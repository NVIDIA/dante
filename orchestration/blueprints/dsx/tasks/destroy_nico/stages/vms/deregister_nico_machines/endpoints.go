// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deregister_nico_machines

import (
	"fmt"
	"net"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

func (t stage) ensureEndpointForwards(sshClient dante_ssh.Client, client nico.EndpointForwarder) (func(), error) {
	request, endpoints := t.endpointForwardPlan()
	return nico.EnsureLocalEndpointForwards(sshClient, client, request, endpoints)
}

func (t stage) endpointForwardPlan() (nico.RESTEndpointForwardRequest, []nico.LocalEndpoint) {
	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)
	endpoints := make([]nico.LocalEndpoint, 0, 2)
	if strings.TrimSpace(t.conf.APIBaseURL) == "" {
		endpoints = append(endpoints, nico.LocalEndpoint{Name: "NICo REST", Host: restProxy.LocalHost, Port: restProxy.LocalPort})
	}
	if strings.TrimSpace(t.conf.APITokenURL) == "" {
		endpoints = append(endpoints, nico.LocalEndpoint{Name: "NICo Keycloak", Host: keycloakProxy.LocalHost, Port: keycloakProxy.LocalPort})
	}
	restEnabled := strings.TrimSpace(t.conf.APIBaseURL) == ""
	temporalEnabled := false
	return nico.RESTEndpointForwardRequest{
		RESTEnabled: &restEnabled, RESTPort: restProxy.LocalPort,
		TemporalEnabled: &temporalEnabled,
		KeycloakPort:    keycloakProxy.LocalPort, KeycloakEnabled: strings.TrimSpace(t.conf.APITokenURL) == "",
	}, endpoints
}

func (t stage) machineFlowRequest(contract nico.OpenAPIContract) (nico.MachineFlowRequest, error) {
	nicoUI := report_visualizer.NormalizeNICoUIConfig(t.workflowConf.Global.Visualizer.NICoUI)
	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)
	baseURL := strings.TrimSpace(t.conf.APIBaseURL)
	if baseURL == "" {
		baseURL = "http://" + net.JoinHostPort(restProxy.LocalHost, fmt.Sprint(restProxy.LocalPort))
	}
	tokenURL := strings.TrimSpace(t.conf.APITokenURL)
	if tokenURL == "" {
		tokenURL = "http://" + net.JoinHostPort(keycloakProxy.LocalHost, fmt.Sprint(keycloakProxy.LocalPort)) + nicoUI.DevelopmentAuth.TokenPath
	}
	clientID := firstConfigured(t.conf.APIClientID, nicoUI.DevelopmentAuth.ClientID)
	clientSecret := firstConfigured(t.conf.APIClientSecret, nicoUI.DevelopmentAuth.ClientSecret)
	organization := firstConfigured(t.conf.APIOrganization, nicoUI.Organization)
	if baseURL == "" || tokenURL == "" || clientID == "" || clientSecret == "" || organization == "" {
		return nico.MachineFlowRequest{}, fmt.Errorf("%s requires REST and Keycloak endpoints, provider-admin client credentials, and organization", stageName)
	}
	return nico.MachineFlowRequest{
		BaseURL: baseURL, TokenURL: tokenURL, ClientID: clientID, ClientSecret: clientSecret,
		Organization: organization, OpenAPISpec: contract.Document,
		OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision,
	}, nil
}

func firstConfigured(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
