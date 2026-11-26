// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package integrate_nico_stratum_sim

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/log"

	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"

	types "github.com/nvidia/dante/src/dante/tasks/dsx/stratumsim/integrate_nico_stratum_sim/types"
)

const (
	TaskName    = "integrate-nico-stratum-sim"
	Description = "Onboards StratumSIM Redfish hardware and complementary UI inventory through NICo APIs"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.IntegrateNicoStratumSim, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (results tasks.WorkflowResults, err error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	if r.DeployNicoStratumSim == nil || strings.TrimSpace(r.DeployNicoStratumSim.PrivateEndpoint) == "" || (r.DeployNicoStratumSim.Dataset == nil && strings.TrimSpace(r.DeployNicoStratumSim.RedfishEndpoint) == "") {
		return r, fmt.Errorf("%s requires deploy-nico-stratum-sim with Redfish enabled earlier in the workflow", TaskName)
	}
	if net.ParseIP(strings.TrimSpace(t.conf.BMCIPAddress)) == nil {
		return r, fmt.Errorf("%s bmc_ip_address must be an IP address", TaskName)
	}
	if t.conf.PollIntervalSeconds <= 0 || t.conf.DiscoveryTimeoutSeconds <= 0 {
		return r, fmt.Errorf("%s polling and discovery timeouts must be positive", TaskName)
	}
	if _, err := stratumsim.WithDatasetPerformance(context.Background(), t.conf.DatasetPerformanceProfile); err != nil {
		return r, err
	}
	if t.conf.DatasetPerformanceProfile == "stress" && r.DeployNicoStratumSim.Dataset == nil {
		return r, fmt.Errorf("stress performance profile requires a StratumSIM dataset")
	}
	if t.conf.SimulateHostLifecycle != nil && *t.conf.SimulateHostLifecycle && net.ParseIP(t.conf.HostDHCPRelayAddress) == nil {
		return r, fmt.Errorf("%s simulated host lifecycle requires host_dhcp_relay_address", TaskName)
	}
	if t.conf.StratumSIMRedfishPort < 1 || t.conf.StratumSIMRedfishPort > 65535 {
		return r, fmt.Errorf("%s StratumSIM Redfish port must be between 1 and 65535", TaskName)
	}
	if t.conf.SiteRootPassword == t.conf.BMCPassword {
		return r, fmt.Errorf("%s site_root_password must differ from the factory bmc_password", TaskName)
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
	defer func() {
		if errors.Is(err, stratumsim.ErrStratumSIMNativeRelayBound) {
			if recoveryErr := client.RestartStratumSIMNativeRelay(t.conf.StratumSIMNamespace, t.conf.StratumSIMService); recoveryErr != nil {
				err = errors.Join(err, fmt.Errorf("recover owned StratumSIM relay: %w", recoveryErr))
			} else {
				log.Notice("Restarted only the owned StratumSIM pod to release its native DHCP relay socket; the task retry will restore the profile")
			}
		}
	}()
	localHost, localPort, err := stratumSIMEndpointHostPort(r.DeployNicoStratumSim.PrivateEndpoint)
	if err != nil {
		return r, fmt.Errorf("parse StratumSIM private endpoint: %w", err)
	}
	_, servicePort, err := stratumSIMEndpointHostPort(r.DeployNicoStratumSim.InClusterEndpoint)
	if err != nil {
		return r, fmt.Errorf("parse StratumSIM in-cluster endpoint: %w", err)
	}
	remoteForwardPort := r.DeployNicoStratumSim.RemoteForwardPort
	if remoteForwardPort == 0 {
		// Checkpoints written before RemoteForwardPort was added used the same
		// loopback port at both ends of the SSH tunnel.
		remoteForwardPort = localPort
	}
	forwardRequest := stratumsim.StratumSIMEndpointForwardRequest{
		Namespace: r.DeployNicoStratumSim.Namespace, Service: r.DeployNicoStratumSim.Service,
		LocalPort: remoteForwardPort, ServicePort: servicePort,
	}
	if err := stratumsim.StopRetainedStratumSIMTunnel(localHost, localPort); err != nil {
		return r, fmt.Errorf("replace prior StratumSIM SSH forward: %w", err)
	}
	if err := client.StartStratumSIMEndpointForward(forwardRequest); err != nil {
		return r, err
	}
	forward, err := dante_ssh.StartLocalForwardUnlessSelfLoop(sshClient, dante_ssh.LocalForwardRequest{
		LocalHost: localHost, LocalPort: localPort,
		RemoteHost: "127.0.0.1", RemotePort: remoteForwardPort,
	}, t.workflowConf.SSH.IPAddress)
	if err != nil {
		_ = client.StopStratumSIMEndpointForward(forwardRequest)
		return r, fmt.Errorf("start StratumSIM SSH forward: %w", err)
	}
	if err := client.CheckStratumSIMHealth(r.DeployNicoStratumSim.PrivateEndpoint, 15*time.Second); err != nil {
		if forward != nil {
			_ = forward.Close()
		}
		_ = client.StopStratumSIMEndpointForward(forwardRequest)
		return r, err
	}
	if err := stratumsim.RetainStratumSIMTunnel(localHost, localPort, forward, closeSSH); err != nil {
		_ = client.StopStratumSIMEndpointForward(forwardRequest)
		return r, err
	}
	retained = true
	if r.DeployNicoStratumSim.Dataset != nil {
		return t.enrollDataset(r, client)
	}
	if err := client.EnsureStratumSIMRedfishProfile(r.DeployNicoStratumSim.PrivateEndpoint, t.conf.StratumSIMSimulatorLabel, t.conf.StratumSIMRedfishPort); err != nil {
		return r, fmt.Errorf("restore empty StratumSIM profile after pod replacement: %w", err)
	}
	identity, err := stratumsim.NewClient("").ObserveStratumSIMNICoIdentity(r.DeployNicoStratumSim.PrivateEndpoint, t.conf.StratumSIMSimulatorLabel, 15*time.Second)
	if err != nil {
		return r, fmt.Errorf("observe StratumSIM Redfish identity: %w", err)
	}
	if err := client.ReconcileSiteExplorerCredentials(nico.SiteExplorerCredentialsRequest{
		SiteRootUsername: t.conf.SiteRootUsername, SiteRootPassword: t.conf.SiteRootPassword,
		UEFIUsername: t.conf.UEFIUsername, DPUUEFIPassword: t.conf.UEFIPassword,
		HostUEFIPassword: t.conf.UEFIPassword,
	}); err != nil {
		return r, err
	}
	certificate, err := client.CreateClientCertificate(nico.ClientCertificateRequest{CommonName: "dante-stratumsim"})
	if err != nil {
		return r, fmt.Errorf("create NICo StratumSIM client certificate: %w", err)
	}
	defer func() {
		if revokeErr := client.RevokeClientCertificate(certificate); revokeErr != nil {
			err = errors.Join(err, revokeErr)
		}
	}()
	ctx, cancel := stratumSIMPhaseContext(time.Duration(t.conf.DiscoveryTimeoutSeconds)*time.Second, "discovery and enrollment")
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = errors.Join(context.Cause(ctx), err)
		}
		cancel()
	}()
	if err := client.ReconcileBMCRootCredentials(ctx, certificate, nico.ForgeAdminRequest{Credentials: []nico.BMCRootCredential{{
		MACAddress: identity.BMCMACAddress, Username: t.conf.BMCUsername, Password: t.conf.BMCPassword,
	}}}); err != nil {
		return r, fmt.Errorf("register StratumSIM BMC credential: %w", err)
	}
	// UI forwards use a separate SSH connection from the retained StratumSIM
	// tunnel. Later validation may replace the StratumSIM tunnel; that must not
	// invalidate the REST, Keycloak, or Kubernetes upstreams used by the UI.
	uiSSHClient, closeUISSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName+"-ui")
	if err != nil {
		return r, err
	}
	uiSSHRetained := false
	defer func() {
		if !uiSSHRetained {
			closeUISSH()
		}
	}()
	uiClient := stratumsim.NewRemoteClient(uiSSHClient, t.workflowConf.GetKubeConfig(r))
	cleanupRESTForwards, err := t.ensureRESTEndpointForwards(uiSSHClient, uiClient)
	if err != nil {
		return r, err
	}
	nico.RetainEndpointTunnelCleanup("nico-ui", func() {
		cleanupRESTForwards()
		closeUISSH()
	})
	uiSSHRetained = true
	machineFlowRequest, err := t.machineFlowRequest(r, client)
	if err != nil {
		return r, err
	}
	session, _, err := stratumsim.NewLifecycleHTTPClient(nil, t.conf.APIInsecureSkipVerify != nil && *t.conf.APIInsecureSkipVerify).OpenMachineFlow(ctx, machineFlowRequest)
	if err != nil {
		return r, fmt.Errorf("open authenticated NICo StratumSIM machine-flow session: %w", err)
	}
	site, err := t.waitForSite(ctx, session)
	if err != nil {
		return r, err
	}
	expected, created, err := t.ensureRESTExpectedMachine(ctx, session, client, certificate, site, identity)
	if err != nil {
		return r, fmt.Errorf("create or reuse NICo REST Expected Machine: %w", err)
	}
	if t.conf.RecreateLinkedMachine != nil && *t.conf.RecreateLinkedMachine && strings.TrimSpace(expected.MachineID) != "" {
		if err := client.ForceDeleteForgeMachine(ctx, certificate, expected.MachineID); err != nil {
			return r, fmt.Errorf("recreate linked StratumSIM Machine %s through NICo Forge: %w", expected.MachineID, err)
		}
	}
	if err := client.SetSiteExplorerMachineCreation(ctx, certificate, true); err != nil {
		return r, err
	}
	proxy := fmt.Sprintf("%s.%s.svc.cluster.local:%d", t.conf.StratumSIMService, t.conf.StratumSIMNamespace, t.conf.StratumSIMRedfishPort)
	if err := client.SetSiteExplorerBMCProxy(ctx, certificate, proxy); err != nil {
		return r, err
	}
	if err := client.ClearSiteExplorerError(ctx, certificate, t.conf.BMCIPAddress); err != nil {
		return r, err
	}
	if err := client.EnableSiteExplorerEndpointLockdown(ctx, certificate, t.conf.BMCIPAddress); err != nil {
		return r, fmt.Errorf("prepare StratumSIM endpoint for NICo machine association: %w", err)
	}
	if _, err := session.TriggerSiteExplorerEndpointAction(ctx, site.ID, t.conf.BMCIPAddress, "ReExplore"); err != nil {
		return r, fmt.Errorf("request StratumSIM endpoint re-exploration through NICo REST: %w", err)
	}
	if t.conf.SimulateHostLifecycle != nil && *t.conf.SimulateHostLifecycle {
		if err := client.PrepareStratumSIMNativeNetworking(ctx, certificate, stratumsim.StratumSIMNativeNetworkRequest{
			SystemUUID: identity.SystemUUID,
			Endpoint:   r.DeployNicoStratumSim.PrivateEndpoint, Namespace: t.conf.StratumSIMNamespace, Service: t.conf.StratumSIMService,
			Label: t.conf.StratumSIMSimulatorLabel, CIDR: t.conf.HostNetworkCIDR, Gateway: t.conf.HostDHCPRelayAddress,
			TransitCIDR: t.conf.HostTransitCIDR, BMCIPAddress: t.conf.BMCIPAddress, BMCMACAddress: identity.BMCMACAddress, RedfishPort: t.conf.StratumSIMRedfishPort,
		}); err != nil {
			return r, err
		}
	}
	machineID, coreMachineID, exploredEndpointAddress, err := t.waitForCoreAndRESTMachine(ctx, session, client, certificate, site, expected, identity, r.DeployNicoStratumSim.PrivateEndpoint)
	if err != nil {
		return r, err
	}
	uiData := stratumsim.NICoUIDataResult{Created: map[string]bool{}}
	if t.conf.PopulateUIData == nil || *t.conf.PopulateUIData {
		// REST inventory convergence gets its own bounded budget, independent
		// of time already spent discovering and enrolling the machine.
		cancel()
		ctx, cancel = stratumSIMPhaseContext(time.Duration(t.conf.DiscoveryTimeoutSeconds)*time.Second, "logical-resource creation and readiness")
		uiData, err = session.EnsureNICoUIData(ctx, stratumsim.NICoUIDataSpec{
			SiteID: site.ID, MachineID: machineID, ResourcePrefix: t.conf.ResourcePrefix,
			IPBlockPrefix: t.conf.IPBlockPrefix, IPBlockPrefixLength: t.conf.IPBlockPrefixLength,
			SubnetPrefixLength: t.conf.SubnetPrefixLength, CreateInstance: t.conf.CreateInstance == nil || *t.conf.CreateInstance,
		})
		if err != nil {
			return r, fmt.Errorf("populate complementary NICo UI data through REST: %w", err)
		}
		if err := t.waitForUIData(ctx, session, client, certificate, expected, identity, r.DeployNicoStratumSim.PrivateEndpoint, uiData); err != nil {
			return r, err
		}
	}
	r.IntegrateNicoStratumSim = &types.Result{
		SiteID: site.ID, ExpectedMachineID: expected.ID, MachineID: machineID, CoreMachineCandidateID: coreMachineID,
		BMCMACAddress: identity.BMCMACAddress, BMCIPAddress: t.conf.BMCIPAddress,
		ChassisSerialNumber: identity.ChassisSerialNumber, ExpectedSerialNumber: identity.ExpectedSerialNumber,
		ExploredEndpointAddress: exploredEndpointAddress, BMCProxy: proxy, Created: created,
		TenantID: uiData.TenantID, TenantAccountID: uiData.TenantAccountID,
		InstanceTypeID: uiData.InstanceTypeID, ComputeAllocationID: uiData.ComputeAllocationID,
		IPBlockID: uiData.IPBlockID, IPAllocationID: uiData.IPAllocationID, TenantIPBlockID: uiData.TenantIPBlockID,
		VPCID: uiData.VPCID, SubnetID: uiData.SubnetID, FlatVPCID: uiData.FlatVPCID,
		OperatingSystemID: uiData.OperatingSystemID, SSHKeyGroupID: uiData.SSHKeyGroupID,
		InstanceID: uiData.InstanceID, CreatedResources: uiData.Created,
	}
	log.Notice("NICo REST and Core onboarded the StratumSIM Redfish machine and complementary UI data", "site_id", site.ID, "expected_machine_id", expected.ID, "core_machine_candidate_id", coreMachineID, "machine_id", machineID, "instance_id", uiData.InstanceID, "explored_endpoint_address", exploredEndpointAddress)
	return r, nil
}

func stratumSIMPhaseContext(timeout time.Duration, phase string) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(context.Background(), timeout, fmt.Errorf("StratumSIM %s phase exceeded %s: %w", phase, timeout, context.DeadlineExceeded))
}

func stratumSIMEndpointHostPort(endpoint string) (string, int, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return "", 0, err
	}
	host := parsed.Hostname()
	port, err := strconv.Atoi(parsed.Port())
	if host == "" || err != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("endpoint must include a valid host and port")
	}
	return host, port, nil
}

func stratumSIMMachineReady(machineID, exploredEndpointAddress, expectedEndpointAddress string) bool {
	return strings.TrimSpace(machineID) != "" &&
		strings.TrimSpace(exploredEndpointAddress) == strings.TrimSpace(expectedEndpointAddress)
}
