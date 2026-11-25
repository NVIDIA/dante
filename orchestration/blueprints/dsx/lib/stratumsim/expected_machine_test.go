// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"google.golang.org/protobuf/reflect/protoreflect"
	"gotest.tools/v3/assert"
)

func TestStratumSIMForgeOperationsSupportDryRun(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	client := NewRemoteClient(nil, "/tmp/kubeconfig")
	certificate, err := client.CreateClientCertificate(nico.ClientCertificateRequest{})
	assert.NilError(t, err)
	assert.NilError(t, client.SetSiteExplorerBMCProxy(context.Background(), certificate, "stratumsim.stratumsim.svc.cluster.local:10000"))
	assert.NilError(t, client.ClearSiteExplorerError(context.Background(), certificate, "192.168.50.250"))
	assert.NilError(t, client.EnableSiteExplorerEndpointLockdown(context.Background(), certificate, "192.168.50.250"))
	expected, created, err := client.EnsureForgeExpectedMachine(context.Background(), certificate, ForgeExpectedMachineRequest{
		BMCMACAddress: "AA:BB:CC:DD:EE:01", BMCIPAddress: "192.168.50.250",
		BMCUsername: "root", BMCPassword: "0penBmc", ChassisSerialNumber: "STRATUMSIM-DGX-1",
	})
	assert.NilError(t, err)
	assert.Assert(t, created)
	assert.Equal(t, expected.ExpectedMachineID, "dry-run-stratumsim-expected")
	assert.NilError(t, client.ForceDeleteForgeMachine(context.Background(), certificate, "fm100stale"))
	state, found, err := client.GetForgeMachineState(context.Background(), certificate, "fm100active")
	assert.NilError(t, err)
	assert.Assert(t, found)
	assert.Equal(t, state, "Ready")
}

func TestForgeExpectedMachineValuesUseHostPoliciesForStratumSIM(t *testing.T) {
	values := forgeExpectedMachineValues(ForgeExpectedMachineRequest{
		BMCMACAddress: "aa:bb:cc:dd:ee:01", BMCIPAddress: "192.168.50.250",
		BMCUsername: "root", BMCPassword: "0penBmc", ChassisSerialNumber: "STRATUMSIM-DGX-1",
	})
	assert.Equal(t, values["dpu_mode"], noDPUMode)
	hostNICs := values["host_nics"].([]map[protoreflect.Name]any)
	assert.Equal(t, len(hostNICs), 1)
	assert.Equal(t, hostNICs[0]["mac_address"], StratumSIMHostMACAddress)
	assert.Equal(t, hostNICs[0]["primary"], true)
	assert.Equal(t, values["replace_host_nics"], true)
	assert.Equal(t, values["bmc_ip_allocation"], fixedBMCIPAllocation)
	assert.Equal(t, values["bmc_retain_credentials"], true)
	profile, ok := values["host_lifecycle_profile"].(map[protoreflect.Name]any)
	assert.Assert(t, ok)
	assert.Equal(t, profile["disable_lockdown"], false)
}
