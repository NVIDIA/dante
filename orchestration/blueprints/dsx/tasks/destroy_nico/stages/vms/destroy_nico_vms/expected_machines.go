// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_vms

import (
	"context"
	"fmt"
	"net"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
)

func (t stage) cleanupExpectedMachines(sshClient dante_ssh.Client, prior *stages.Results) ([]string, error) {
	ids := createdExpectedMachineIDs(prior)
	if len(ids) == 0 || (t.conf.CleanupExpectedMachines != nil && !*t.conf.CleanupExpectedMachines) {
		return nil, nil
	}
	sourcePath := strings.TrimSpace(t.conf.SourcePath)
	if sourcePath == "" && prior.Deploy.ConfigureNico != nil {
		sourcePath = strings.TrimSpace(prior.Deploy.ConfigureNico.SourcePath)
	}
	if sourcePath == "" && prior.Deploy.CheckoutNicoSource != nil {
		sourcePath = strings.TrimSpace(prior.Deploy.CheckoutNicoSource.SourcePath)
	}
	if sourcePath == "" {
		return nil, fmt.Errorf("clean up DANTE-owned Expected Machines: source_path is required when exercise-nico-machine-flow created records")
	}
	remoteNICo := nico.NewRemoteClient(sshClient, "")
	contract, err := remoteNICo.LoadOpenAPIContract(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("load deployed NICo OpenAPI contract for Expected Machine cleanup: %w", err)
	}
	request, forwardRequest, endpoints, err := t.cleanupMachineFlowRequest(contract)
	if err != nil {
		return nil, err
	}
	closeForwards, err := nico.EnsureLocalEndpointForwards(sshClient, remoteNICo, forwardRequest, endpoints)
	if err != nil {
		return nil, err
	}
	defer closeForwards()
	httpClient := nico.NewLifecycleHTTPClient(nil, t.conf.APIInsecureSkipVerify != nil && *t.conf.APIInsecureSkipVerify)
	session, _, err := httpClient.OpenMachineFlow(context.Background(), request)
	if err != nil {
		return nil, fmt.Errorf("open authenticated NICo session for Expected Machine cleanup: %w", err)
	}
	removed := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, err := session.DeleteExpectedMachine(context.Background(), id); err != nil {
			return removed, fmt.Errorf("delete DANTE-owned Expected Machine %s: %w", id, err)
		}
		removed = append(removed, id)
	}
	return removed, nil
}

func createdExpectedMachineIDs(prior *stages.Results) []string {
	if prior.Deploy.ExerciseNicoMachineFlow == nil {
		return nil
	}
	ids := make([]string, 0, len(prior.Deploy.ExerciseNicoMachineFlow.ExpectedMachines))
	seen := make(map[string]bool)
	for _, machine := range prior.Deploy.ExerciseNicoMachineFlow.ExpectedMachines {
		id := strings.TrimSpace(machine.ID)
		if !machine.Created || id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

func (t stage) cleanupMachineFlowRequest(contract nico.OpenAPIContract) (nico.MachineFlowRequest, nico.RESTEndpointForwardRequest, []nico.LocalEndpoint, error) {
	nicoUI := report_visualizer.NormalizeNICoUIConfig(t.workflowConf.Global.Visualizer.NICoUI)
	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)
	baseURL := strings.TrimSpace(t.conf.APIBaseURL)
	endpoints := make([]nico.LocalEndpoint, 0, 2)
	if baseURL == "" {
		baseURL = "http://" + net.JoinHostPort(restProxy.LocalHost, fmt.Sprint(restProxy.LocalPort))
		endpoints = append(endpoints, nico.LocalEndpoint{Name: "NICo REST", Host: restProxy.LocalHost, Port: restProxy.LocalPort})
	}
	tokenURL := strings.TrimSpace(t.conf.APITokenURL)
	if tokenURL == "" {
		tokenURL = "http://" + net.JoinHostPort(keycloakProxy.LocalHost, fmt.Sprint(keycloakProxy.LocalPort)) + nicoUI.DevelopmentAuth.TokenPath
		endpoints = append(endpoints, nico.LocalEndpoint{Name: "NICo Keycloak", Host: keycloakProxy.LocalHost, Port: keycloakProxy.LocalPort})
	}
	clientID := firstCleanupValue(t.conf.APIClientID, nicoUI.DevelopmentAuth.ClientID)
	clientSecret := firstCleanupValue(t.conf.APIClientSecret, nicoUI.DevelopmentAuth.ClientSecret)
	organization := firstCleanupValue(t.conf.APIOrganization, nicoUI.Organization)
	if clientID == "" || clientSecret == "" || organization == "" {
		return nico.MachineFlowRequest{}, nico.RESTEndpointForwardRequest{}, nil, fmt.Errorf("expected machine cleanup requires provider-admin client credentials and organization")
	}
	request := nico.MachineFlowRequest{
		BaseURL: baseURL, TokenURL: tokenURL, ClientID: clientID, ClientSecret: clientSecret,
		Organization: organization, OpenAPISpec: contract.Document,
		OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision,
	}
	restEnabled := strings.TrimSpace(t.conf.APIBaseURL) == ""
	temporalEnabled := false
	forwardRequest := nico.RESTEndpointForwardRequest{
		RESTEnabled: &restEnabled, RESTPort: restProxy.LocalPort,
		TemporalEnabled: &temporalEnabled,
		KeycloakPort:    keycloakProxy.LocalPort, KeycloakEnabled: strings.TrimSpace(t.conf.APITokenURL) == "",
	}
	return request, forwardRequest, endpoints, nil
}

func firstCleanupValue(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
