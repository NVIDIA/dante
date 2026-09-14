// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package integrate_nico_stratum_sim

import (
	"fmt"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/dataset"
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
	uiClient := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	cleanup, err := t.ensureRESTEndpointForwards(sshClient, uiClient)
	if err != nil {
		closeSSH()
		return err
	}
	nico.RetainEndpointTunnelCleanup("nico-ui", func() { cleanup(); closeSSH() })
	return nil
}

func (t Task) populateDatasetUI(r tasks.WorkflowResults, client nico.Client, cert *nico.ClientCertificate) (tasks.WorkflowResults, error) {
	ctx, cancel := stratumSIMPhaseContext(time.Duration(t.conf.DiscoveryTimeoutSeconds)*time.Second, "dataset REST projection and logical resources")
	defer cancel()
	request, err := t.machineFlowRequest(r, client)
	if err != nil {
		return r, err
	}
	session, _, err := nico.NewLifecycleHTTPClient(nil, t.conf.APIInsecureSkipVerify != nil && *t.conf.APIInsecureSkipVerify).OpenMachineFlow(ctx, request)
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
	machines := map[string]string{}
	primary := ""
	for _, device := range report.Model.Devices {
		if device.Role != "host" {
			continue
		}
		expectedID := ""
		for _, link := range report.Enrollment.Links {
			if link.Label == device.Label {
				expectedID = link.ExpectedID
			}
		}
		for {
			expected, err := session.WaitForStratumSIMExpectedMachine(ctx, expectedID, time.Duration(t.conf.PollIntervalSeconds)*time.Second)
			if err != nil {
				return r, err
			}
			if expected.MachineID != "" {
				machine, _, e := session.GetMachine(ctx, expected.MachineID)
				if e != nil && !nico.IsRetryableMachineFlowReadError(e) {
					return r, e
				}
				if e == nil {
					if machine.SiteID != site.ID || machine.ID != report.Enrollment.Hosts[device.Label].MachineID {
						return r, fmt.Errorf("dataset REST Machine identity differs for %s", device.Label)
					}
					if stratumSIMMachineUsableForUI(machine) {
						machines[device.Label] = machine.ID
						if primary == "" {
							primary = machine.ID
						}
						break
					}
				}
			}
			select {
			case <-ctx.Done():
				return r, fmt.Errorf("wait for dataset REST Machine %s: %w", device.Label, ctx.Err())
			case <-time.After(time.Duration(t.conf.PollIntervalSeconds) * time.Second):
			}
		}
	}
	if t.conf.PopulateUIData == nil || *t.conf.PopulateUIData {
		data, e := session.EnsureNICoUIData(ctx, nico.NICoUIDataSpec{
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
		var scoutRequests []nico.StratumSIMHostRequest
		for _, device := range report.Model.Devices {
			if device.Role != "host" {
				continue
			}
			for _, link := range report.Enrollment.Links {
				if link.Label == device.Label {
					request := t.datasetHostRequest(r, device, link.ExpectedID)
					if request.Enabled {
						scoutRequests = append(scoutRequests, request)
					}
				}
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
			log.Notice("Dataset logical-resource readiness", "statuses", statuses)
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
	for {
		err = session.VerifyStratumSIMDatasetUITopology(ctx, site.ID, report.Model, report.Enrollment.Links)
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return r, fmt.Errorf("dataset UI topology: %v: %w", err, ctx.Err())
		case <-time.After(time.Duration(t.conf.PollIntervalSeconds) * time.Second):
		}
	}
	report.Enrollment.UIVerified = true
	log.Notice("Selected dataset inventory and logical resources verified through NICo REST; component operational readiness is not claimed", "hosts", len(machines), "racks", len(report.SelectedRacks))
	return r, nil
}
