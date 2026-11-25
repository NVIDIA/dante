// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package integrate_nico_stratum_sim

import (
	"context"
	"fmt"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
)

// Restore process-local UI tunnels before the long hardware phases, including
// when deployment tasks were restored from checkpoints rather than executed.
func (t Task) prepareDatasetUIEndpoints(r tasks.WorkflowResults) error {
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName+"-dataset-ui")
	if err != nil {
		return err
	}
	uiClient := stratumsim.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	cleanup, err := t.ensureRESTEndpointForwards(sshClient, uiClient)
	if err != nil {
		closeSSH()
		return err
	}
	nico.RetainEndpointTunnelCleanup("nico-ui", func() { cleanup(); closeSSH() })
	return nil
}

func (t Task) populateDatasetUI(parent context.Context, r tasks.WorkflowResults, client stratumsim.Client, cert *stratumsim.ClientCertificate) (tasks.WorkflowResults, error) {
	ctx, cancel := datasetUIPhaseContext(parent, time.Duration(t.conf.DiscoveryTimeoutSeconds)*time.Second, t.conf.DatasetPerformanceProfile)
	defer cancel()
	ctx, err := stratumsim.WithDatasetPerformance(ctx, t.conf.DatasetPerformanceProfile)
	if err != nil {
		return r, err
	}
	request, err := t.machineFlowRequest(r, client)
	if err != nil {
		return r, err
	}
	// Bulk instance writes can exceed the default request deadline. Keep a
	// bounded timeout without changing the single-host/VM client.
	session, _, err := stratumsim.NewLifecycleHTTPClientWithTimeout(nil, t.conf.APIInsecureSkipVerify != nil && *t.conf.APIInsecureSkipVerify, 2*time.Minute).OpenMachineFlow(ctx, request)
	if err != nil {
		return r, err
	}
	session.EnableStratumSIMDatasetTokenRefresh()
	site, err := t.waitForSite(ctx, session)
	if err != nil {
		return r, err
	}
	r.IntegrateNicoStratumSim.SiteID = site.ID
	report := r.IntegrateNicoStratumSim.Dataset
	var hosts []stratumsim.StratumSIMDatasetRESTHost
	linksByLabel := map[string]dataset.DeviceLink{}
	for _, link := range report.Enrollment.Links {
		linksByLabel[link.Label] = link
	}
	primary := ""
	for _, device := range report.Model.Devices {
		if device.Role != "host" {
			continue
		}
		host := stratumsim.StratumSIMDatasetRESTHost{Label: device.Label, ExpectedID: linksByLabel[device.Label].ExpectedID, MachineID: report.Enrollment.Hosts[device.Label].MachineID}
		hosts = append(hosts, host)
		if primary == "" {
			primary = host.MachineID
		}
	}
	machines, err := session.WaitForStratumSIMDatasetRESTHosts(ctx, site.ID, hosts, time.Duration(t.conf.PollIntervalSeconds)*time.Second)
	if err != nil {
		return r, err
	}
	if t.conf.PopulateUIData == nil || *t.conf.PopulateUIData {
		if t.conf.SimulateHostLifecycle != nil && *t.conf.SimulateHostLifecycle {
			recoveryHosts := map[string]stratumsim.StratumSIMHostRequest{}
			for _, device := range report.Model.Devices {
				if device.Role == "host" {
					recoveryHosts[machines[device.Label]] = t.datasetHostRequest(r, device, linksByLabel[device.Label].ExpectedID)
				}
			}
			if err := session.EnableStratumSIMDatasetInstanceRecovery(client, cert, recoveryHosts); err != nil {
				return r, err
			}
		}
		data, e := session.EnsureNICoUIData(ctx, stratumsim.NICoUIDataSpec{
			SiteID: site.ID, MachineID: primary, Machines: machines, ResourcePrefix: t.conf.ResourcePrefix,
			HardwareName: "vera-rubin-compute-tray", HardwareDescription: "StratumSIM Vera Rubin dataset; one compute tray per simulated host",
			IPBlockPrefix: t.conf.IPBlockPrefix, IPBlockPrefixLength: t.conf.IPBlockPrefixLength, SubnetPrefixLength: t.conf.SubnetPrefixLength,
			CreateInstance: t.conf.CreateInstance == nil || *t.conf.CreateInstance,
		})
		r.IntegrateNicoStratumSim.DatasetUI = &dataset.UIInventory{Instances: data.InstanceIDs, Resources: map[string]string{
			"tenant": data.TenantID, "tenant-account": data.TenantAccountID, "instance-type": data.InstanceTypeID,
			"compute-allocation": data.ComputeAllocationID, "ip-block": data.IPBlockID, "ip-allocation": data.IPAllocationID,
			"tenant-ip-block": data.TenantIPBlockID, "vpc": data.VPCID, "subnet": data.SubnetID, "flat-vpc": data.FlatVPCID,
			"operating-system": data.OperatingSystemID, "ssh-key-group": data.SSHKeyGroupID,
		}}
		if e != nil {
			return r, e
		}
		var scoutRequests []stratumsim.StratumSIMHostRequest
		for _, device := range report.Model.Devices {
			if device.Role != "host" {
				continue
			}
			request := t.datasetHostRequest(r, device, linksByLabel[device.Label].ExpectedID)
			if request.Enabled {
				scoutRequests = append(scoutRequests, request)
			}
		}
		for {
			if _, e := client.ReconcileStratumSIMDatasetHosts(ctx, cert, scoutRequests); e != nil {
				return r, e
			}
			statuses, ready, e := session.ObserveNICoUIData(ctx, data)
			r.IntegrateNicoStratumSim.DatasetUI.Statuses = statuses
			if e != nil && !nico.IsRetryableMachineFlowReadError(e) {
				return r, e
			}
			counts := map[string]int{}
			for _, status := range statuses {
				counts[status]++
			}
			log.Notice("Dataset logical-resource readiness", "status_counts", counts, "ready", ready)
			if ready {
				break
			}
			select {
			case <-ctx.Done():
				return r, fmt.Errorf("dataset logical-resource readiness: %w", ctx.Err())
			case <-time.After(time.Duration(t.conf.PollIntervalSeconds) * time.Second):
			}
		}
	}
	if err := waitDatasetUITopology(ctx, 5*time.Minute, time.Duration(t.conf.PollIntervalSeconds)*time.Second, func(ctx context.Context) error {
		return session.VerifyStratumSIMDatasetUITopology(ctx, site.ID, report.Model, report.Enrollment.Links)
	}); err != nil {
		return r, err
	}
	report.Enrollment.UIVerified = true
	log.Notice("Selected dataset inventory and logical resources verified through NICo REST; component operational readiness is not claimed", "hosts", len(machines), "racks", len(report.SelectedRacks))
	return r, nil
}

func datasetUIPhaseContext(parent context.Context, timeout time.Duration, profile string) (context.Context, context.CancelFunc) {
	if profile == "stress" {
		// A benchmark must not gain a fresh budget when it enters the UI phase.
		return context.WithCancel(parent)
	}
	return stratumSIMPhaseContext(timeout, "dataset REST projection and logical resources")
}

func waitDatasetUITopology(parent context.Context, timeout, interval time.Duration, verify func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	started := time.Now()
	for attempt := 1; ; attempt++ {
		err := verify(ctx)
		if err == nil {
			return nil
		}
		retryable := stratumsim.IsDatasetUITopologyPending(err) || nico.IsRetryableMachineFlowReadError(err)
		log.Notice("Dataset UI topology verification", "verification_attempt", attempt, "elapsed_seconds", time.Since(started).Seconds(), "retryable", retryable, "error", err)
		if !retryable {
			return fmt.Errorf("dataset UI topology: %w", err)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("dataset UI topology: %v: %w", err, ctx.Err())
		case <-time.After(interval):
		}
	}
}
