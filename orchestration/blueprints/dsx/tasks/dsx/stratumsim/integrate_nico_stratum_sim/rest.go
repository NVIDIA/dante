// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package integrate_nico_stratum_sim

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"

	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

func (t Task) ensureRESTEndpointForwards(sshClient dante_ssh.Client, client stratumsim.Client) (func(), error) {
	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	temporalProxy := report_visualizer.NormalizeTemporalProxyConfig(t.workflowConf.Global.Visualizer.TemporalProxy)
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)
	kubernetesProxy := report_visualizer.NormalizeNICoKubernetesProxyConfig(t.workflowConf.Global.Visualizer.NICoK8sProxy)
	// Replace the deployment task's retained group so this final integration
	// task owns every UI upstream on the same retained SSH connection.
	nico.StopRetainedEndpointTunnelCleanup("nico-ui")
	endpoints := make([]nico.LocalEndpoint, 0, 3)
	if strings.TrimSpace(t.conf.APIBaseURL) == "" {
		endpoints = append(endpoints, nico.LocalEndpoint{Name: "NICo REST", Host: restProxy.LocalHost, Port: restProxy.LocalPort, RemotePort: restProxy.RemotePort})
	}
	if strings.TrimSpace(t.conf.APITokenURL) == "" {
		endpoints = append(endpoints, nico.LocalEndpoint{Name: "NICo Keycloak", Host: keycloakProxy.LocalHost, Port: keycloakProxy.LocalPort, RemotePort: keycloakProxy.RemotePort})
	}
	if kubernetesProxy.Enabled != nil && *kubernetesProxy.Enabled {
		if err := client.KubernetesStatusProxy(nico.KubernetesStatusProxyRequest{Port: kubernetesProxy.RemotePort}).StartProxy(); err != nil {
			return func() {}, fmt.Errorf("prepare NICo Kubernetes status endpoint: %w", err)
		}
		endpoints = append(endpoints, nico.LocalEndpoint{Name: "NICo Kubernetes status", Host: kubernetesProxy.LocalHost, Port: kubernetesProxy.LocalPort, RemotePort: kubernetesProxy.RemotePort})
	}
	request := nico.RESTEndpointForwardRequest{
		RESTPort: restProxy.RemotePort, TemporalPort: temporalProxy.RemotePort,
		KeycloakPort: keycloakProxy.RemotePort, KeycloakEnabled: true,
	}
	return nico.EnsureLocalEndpointForwards(sshClient, client, request, endpoints)
}

func (t Task) machineFlowRequest(r tasks.WorkflowResults, client stratumsim.Client) (nico.MachineFlowRequest, error) {
	sourcePath := strings.TrimSpace(t.conf.SourcePath)
	if sourcePath == "" && r.DeployNico != nil && r.DeployNico.ConfigureNico != nil {
		sourcePath = strings.TrimSpace(r.DeployNico.ConfigureNico.SourcePath)
	}
	if sourcePath == "" {
		return nico.MachineFlowRequest{}, fmt.Errorf("%s requires source_path or a configure-nico result", TaskName)
	}
	contract, err := client.LoadOpenAPIContract(sourcePath)
	if err != nil {
		return nico.MachineFlowRequest{}, fmt.Errorf("load deployed NICo OpenAPI contract: %w", err)
	}
	nicoUI := report_visualizer.NormalizeNICoUIConfig(t.workflowConf.Global.Visualizer.NICoUI)
	restProxy := report_visualizer.NormalizeNICoRESTProxyConfig(t.workflowConf.Global.Visualizer.NICoRESTProxy)
	keycloakProxy := report_visualizer.NormalizeKeycloakProxyConfig(t.workflowConf.Global.Visualizer.KeycloakProxy)
	baseURL := firstConfigured(t.conf.APIBaseURL, "http://"+net.JoinHostPort(restProxy.LocalHost, fmt.Sprint(restProxy.LocalPort)))
	tokenURL := firstConfigured(t.conf.APITokenURL, "http://"+net.JoinHostPort(keycloakProxy.LocalHost, fmt.Sprint(keycloakProxy.LocalPort))+nicoUI.DevelopmentAuth.TokenPath)
	request := nico.MachineFlowRequest{
		BaseURL: baseURL, TokenURL: tokenURL,
		ClientID:     firstConfigured(t.conf.APIClientID, nicoUI.DevelopmentAuth.ClientID),
		ClientSecret: firstConfigured(t.conf.APIClientSecret, nicoUI.DevelopmentAuth.ClientSecret),
		Organization: firstConfigured(t.conf.APIOrganization, nicoUI.Organization),
		OpenAPISpec:  contract.Document, OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision,
	}
	if request.BaseURL == "" || request.TokenURL == "" || request.ClientID == "" || request.ClientSecret == "" || request.Organization == "" {
		return nico.MachineFlowRequest{}, fmt.Errorf("%s requires REST and Keycloak endpoints, provider-admin client credentials, and organization", TaskName)
	}
	return request, nil
}

func (t Task) waitForSite(ctx context.Context, session *stratumsim.MachineFlowSession) (nico.MachineFlowSite, error) {
	name := strings.TrimSpace(t.conf.SiteName)
	if name == "" {
		return nico.MachineFlowSite{}, fmt.Errorf("%s requires site_name", TaskName)
	}
	ticker := time.NewTicker(time.Duration(t.conf.PollIntervalSeconds) * time.Second)
	defer ticker.Stop()
	for {
		site, _, err := session.FindSite(ctx, name)
		if err == nil {
			return site, nil
		}
		if !nico.IsRetryableMachineFlowReadError(err) {
			return nico.MachineFlowSite{}, err
		}
		select {
		case <-ctx.Done():
			return nico.MachineFlowSite{}, fmt.Errorf("wait for NICo REST Site %q: %w", name, ctx.Err())
		case <-ticker.C:
		}
	}
}

func (t Task) ensureRESTExpectedMachine(ctx context.Context, session *stratumsim.MachineFlowSession, client stratumsim.Client, certificate *stratumsim.ClientCertificate, site nico.MachineFlowSite, identity stratumsim.StratumSIMNICoIdentity) (nico.ExpectedMachine, bool, error) {
	_ = site
	link, created, err := client.EnsureForgeExpectedMachine(ctx, certificate, stratumsim.ForgeExpectedMachineRequest{
		BMCMACAddress: identity.BMCMACAddress, BMCIPAddress: t.conf.BMCIPAddress,
		BMCUsername: t.conf.BMCUsername, BMCPassword: t.conf.BMCPassword,
		ChassisSerialNumber: identity.ExpectedSerialNumber,
	})
	if err != nil {
		return nico.ExpectedMachine{}, false, err
	}
	expected, err := session.WaitForStratumSIMExpectedMachine(ctx, link.ExpectedMachineID, time.Duration(t.conf.PollIntervalSeconds)*time.Second)
	if err != nil {
		return nico.ExpectedMachine{}, false, fmt.Errorf("observe Forge Expected Machine %s through NICo REST: %w", link.ExpectedMachineID, err)
	}
	return expected, created, nil
}

func (t Task) waitForCoreAndRESTMachine(ctx context.Context, session *stratumsim.MachineFlowSession, client stratumsim.Client, certificate *stratumsim.ClientCertificate, site nico.MachineFlowSite, expected nico.ExpectedMachine, identity stratumsim.StratumSIMNICoIdentity, nativeEndpoint string) (restID, coreID, endpoint string, err error) {
	ticker := time.NewTicker(time.Duration(t.conf.PollIntervalSeconds) * time.Second)
	defer ticker.Stop()
	request := nico.ExpectedMachineLinksRequest{ExpectedMachines: []nico.ExpectedMachineLinkIdentity{{
		ExpectedMachineID: expected.ID, BMCMACAddress: identity.BMCMACAddress, ChassisSerialNumber: identity.ExpectedSerialNumber,
	}}}
	var coreMachineID string
	var exploredEndpoint string
	var lastMachineStatus string
	var lastMachineMessage string
	defer func() {
		if err != nil {
			err = fmt.Errorf("StratumSIM machine readiness: core_machine_id=%q explored_endpoint_address=%q machine_status=%q machine_message=%q: %w", coreMachineID, exploredEndpoint, lastMachineStatus, lastMachineMessage, err)
		}
	}()
	staleCollisionDeleted := false
	for {
		if t.conf.SimulateHostLifecycle != nil && *t.conf.SimulateHostLifecycle {
			scout, scoutErr := client.ReconcileStratumSIMHost(ctx, certificate, stratumsim.StratumSIMHostRequest{
				Enabled: true, ExpectedMachineID: expected.ID, BMCIPAddress: t.conf.BMCIPAddress,
				DHCPRelayAddress: t.conf.HostDHCPRelayAddress, Identity: identity,
				NativeEndpoint: nativeEndpoint, SimulatorLabel: t.conf.StratumSIMSimulatorLabel, HostNetworkCIDR: t.conf.HostNetworkCIDR,
			})
			if scoutErr != nil {
				return "", coreMachineID, exploredEndpoint, scoutErr
			}
			if len(scout.Actions) > 0 {
				log.Notice("StratumSIM simulated scout actions completed", "machine_id", scout.MachineID, "state", scout.State, "simulated_actions", scout.Actions)
			}
		}
		links, linkErr := client.GetExpectedMachineLinks(ctx, certificate, request)
		if linkErr != nil {
			return "", "", "", linkErr
		}
		if len(links) == 1 {
			coreMachineID = strings.TrimSpace(links[0].MachineID)
			exploredEndpoint = strings.TrimSpace(links[0].ExploredEndpointAddress)
			if dante_exec.DefaultExecMode == "dry-run" {
				exploredEndpoint = t.conf.BMCIPAddress
			}
		}
		observed, _, restErr := session.GetExpectedMachine(ctx, expected.ID)
		if restErr != nil && !nico.IsRetryableMachineFlowReadError(restErr) {
			return "", coreMachineID, exploredEndpoint, restErr
		}
		machineID := strings.TrimSpace(observed.MachineID)
		if stratumSIMMachineReady(coreMachineID, exploredEndpoint, t.conf.BMCIPAddress) && machineID != "" {
			machine, _, machineErr := session.GetMachine(ctx, machineID)
			if machineErr == nil {
				if machine.ID != machineID || machine.SiteID != site.ID {
					return "", coreMachineID, exploredEndpoint, fmt.Errorf("NICo REST Machine %s has an unexpected identity or Site", machineID)
				}
				lastMachineStatus = strings.TrimSpace(machine.Status)
				lastMachineMessage = latestMachineStatusMessage(machine)
				if t.conf.RecreateLinkedMachine != nil && *t.conf.RecreateLinkedMachine && !staleCollisionDeleted && staleStratumSIMMachineCollision(machine) {
					coreState, coreFound, stateErr := client.GetForgeMachineState(ctx, certificate, machineID)
					if stateErr != nil {
						return "", coreMachineID, exploredEndpoint, stateErr
					}
					if coreFound && strings.TrimSpace(coreState) != "" {
						staleCollisionDeleted = true
						continue
					}
					if _, deleteErr := session.DeleteMachine(ctx, machineID); deleteErr != nil {
						if !strings.Contains(strings.ToLower(deleteErr.Error()), "missing on site less than") {
							return "", coreMachineID, exploredEndpoint, fmt.Errorf("delete stale NICo Machine collision %s through REST: %w", machineID, deleteErr)
						}
						if forceErr := client.ForceDeleteForgeMachine(ctx, certificate, machineID); forceErr != nil {
							return "", coreMachineID, exploredEndpoint, forceErr
						}
						if _, _, ensureErr := client.EnsureForgeExpectedMachine(ctx, certificate, stratumsim.ForgeExpectedMachineRequest{
							BMCMACAddress: identity.BMCMACAddress, BMCIPAddress: t.conf.BMCIPAddress,
							BMCUsername: t.conf.BMCUsername, BMCPassword: t.conf.BMCPassword,
							ChassisSerialNumber: identity.ExpectedSerialNumber,
						}); ensureErr != nil {
							return "", coreMachineID, exploredEndpoint, fmt.Errorf("reconcile Expected Machine after stale collision deletion: %w", ensureErr)
						}
						if lockdownErr := client.EnableSiteExplorerEndpointLockdown(ctx, certificate, t.conf.BMCIPAddress); lockdownErr != nil {
							return "", coreMachineID, exploredEndpoint, lockdownErr
						}
						if clearErr := client.ClearSiteExplorerError(ctx, certificate, t.conf.BMCIPAddress); clearErr != nil {
							return "", coreMachineID, exploredEndpoint, clearErr
						}
					}
					staleCollisionDeleted = true
					continue
				}
				if stratumSIMMachineUsableForUI(machine) {
					return machineID, coreMachineID, exploredEndpoint, nil
				}
			}
			if machineErr != nil && !nico.IsRetryableMachineFlowReadError(machineErr) {
				return "", coreMachineID, exploredEndpoint, machineErr
			}
		}
		select {
		case <-ctx.Done():
			return "", coreMachineID, exploredEndpoint, fmt.Errorf("wait for NICo REST Expected Machine %s and a Ready, Reset, or InUse Machine: %w", expected.ID, ctx.Err())
		case <-ticker.C:
		}
	}
}

func (t Task) waitForUIData(ctx context.Context, session *stratumsim.MachineFlowSession, client stratumsim.Client, certificate *stratumsim.ClientCertificate, expected nico.ExpectedMachine, identity stratumsim.StratumSIMNICoIdentity, endpoint string, result stratumsim.NICoUIDataResult) (err error) {
	ticker := time.NewTicker(time.Duration(t.conf.PollIntervalSeconds) * time.Second)
	defer ticker.Stop()
	var statuses map[string]string
	defer func() {
		if err != nil {
			err = fmt.Errorf("StratumSIM logical-resource readiness (last=%v): %w", statuses, err)
		}
	}()
	for {
		if t.conf.SimulateHostLifecycle != nil && *t.conf.SimulateHostLifecycle {
			_, err := client.ReconcileStratumSIMHost(ctx, certificate, stratumsim.StratumSIMHostRequest{
				Enabled: true, ExpectedMachineID: expected.ID, BMCIPAddress: t.conf.BMCIPAddress,
				DHCPRelayAddress: t.conf.HostDHCPRelayAddress, Identity: identity,
				NativeEndpoint: endpoint, SimulatorLabel: t.conf.StratumSIMSimulatorLabel, HostNetworkCIDR: t.conf.HostNetworkCIDR,
			})
			if err != nil {
				return err
			}
		}
		observed, ready, observeErr := session.ObserveNICoUIData(ctx, result)
		if observed != nil {
			statuses = observed
		}
		err = observeErr
		if err != nil && !nico.IsRetryableMachineFlowReadError(err) {
			return err
		}
		if ready {
			log.Notice("StratumSIM logical resources verified healthy through NICo REST", "resource_statuses", statuses)
			return nil
		}
		log.Notice("Waiting for StratumSIM logical-resource readiness", "resource_statuses", statuses)
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for healthy NICo UI resources (last=%v): %w", statuses, ctx.Err())
		case <-ticker.C:
		}
	}
}

func staleStratumSIMMachineCollision(machine nico.MachineFlowMachine) bool {
	return strings.EqualFold(strings.TrimSpace(machine.Status), "Error") &&
		strings.Contains(strings.ToLower(latestMachineStatusMessage(machine)), "missing on site") &&
		strings.TrimSpace(machine.Metadata.BMCInfo.MACAddress) == ""
}

func stratumSIMMachineUsableForUI(machine nico.MachineFlowMachine) bool {
	return strings.EqualFold(strings.TrimSpace(machine.Status), "Ready") ||
		strings.EqualFold(strings.TrimSpace(machine.Status), "Reset") ||
		strings.EqualFold(strings.TrimSpace(machine.Status), "InUse")
}

func latestMachineStatusMessage(machine nico.MachineFlowMachine) string {
	if len(machine.StatusHistory) == 0 {
		return ""
	}
	return strings.TrimSpace(machine.StatusHistory[len(machine.StatusHistory)-1].Message)
}

func firstConfigured(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}
