// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package integrate_nico_stratum_sim

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_stratum_sim/types"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/integrate_nico_stratum_sim/types"
	"gotest.tools/v3/assert"
)

func TestIntegrationRequiresRedfishDeploymentResult(t *testing.T) {
	_, err := (Task{}).Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "requires deploy-stratum-sim with Redfish enabled")
}

func TestIntegrationRejectsInvalidStaticBMCAddressBeforeConnecting(t *testing.T) {
	task := Task{conf: types.Config{BMCIPAddress: "not-an-ip"}}
	_, err := task.Run(tasks.WorkflowResults{DeployStratumSim: &deploy_types.Result{
		PrivateEndpoint: "http://127.0.0.1:18089", RedfishEndpoint: "https://stratumsim:10000",
	}})
	assert.ErrorContains(t, err, "bmc_ip_address must be an IP address")
}

func TestIntegrationRejectsFactoryPasswordAsSiteRoot(t *testing.T) {
	task := Task{conf: types.Config{
		BMCIPAddress: "192.168.50.250", BMCPassword: "same-password",
		SiteRootPassword: "same-password", PollIntervalSeconds: 5,
		DiscoveryTimeoutSeconds: 60, StratumSIMRedfishPort: 10000,
	}}
	_, err := task.Run(tasks.WorkflowResults{DeployStratumSim: &deploy_types.Result{
		PrivateEndpoint: "http://127.0.0.1:18089", RedfishEndpoint: "https://stratumsim:10000",
	}})
	assert.ErrorContains(t, err, "site_root_password must differ")
}

func TestStratumSIMMachineReadyRequiresMachineAndExactEndpoint(t *testing.T) {
	assert.Assert(t, stratumSIMMachineReady("fm100hs123", "192.168.50.250", "192.168.50.250"))
	assert.Assert(t, !stratumSIMMachineReady("", "192.168.50.250", "192.168.50.250"))
	assert.Assert(t, !stratumSIMMachineReady("fm100hs123", "", "192.168.50.250"))
	assert.Assert(t, !stratumSIMMachineReady("fm100hs123", "192.168.50.251", "192.168.50.250"))
}

func TestStratumSIMMachineUsableForUIRequiresReadyOrReset(t *testing.T) {
	assert.Assert(t, stratumSIMMachineUsableForUI(nico.MachineFlowMachine{Status: "Ready"}))
	assert.Assert(t, stratumSIMMachineUsableForUI(nico.MachineFlowMachine{Status: "Reset"}))
	assert.Assert(t, !stratumSIMMachineUsableForUI(nico.MachineFlowMachine{Status: "Error"}))
}

func TestStaleStratumSIMMachineCollisionRequiresMissingHardwareIdentity(t *testing.T) {
	stale := nico.MachineFlowMachine{
		Status:        "Error",
		StatusHistory: []nico.MachineStatusHistory{{Message: "Machine is missing on Site."}},
	}
	assert.Assert(t, staleStratumSIMMachineCollision(stale))
	stale.Metadata.BMCInfo.MACAddress = "aa:bb:cc:dd:ee:01"
	assert.Assert(t, !staleStratumSIMMachineCollision(stale))
	stale.Metadata.BMCInfo.MACAddress = ""
	stale.StatusHistory[0].Message = "A different error"
	assert.Assert(t, !staleStratumSIMMachineCollision(stale))
}

func TestStratumSIMEndpointHostPort(t *testing.T) {
	host, port, err := stratumSIMEndpointHostPort("http://127.0.0.1:18089")
	assert.NilError(t, err)
	assert.Equal(t, host, "127.0.0.1")
	assert.Equal(t, port, 18089)

	_, _, err = stratumSIMEndpointHostPort("http://127.0.0.1")
	assert.ErrorContains(t, err, "valid host and port")
}
