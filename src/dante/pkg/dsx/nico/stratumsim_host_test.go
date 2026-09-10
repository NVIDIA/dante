// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"gotest.tools/v3/assert"
	"testing"
)

func TestStratumSIMScoutRetryLeavesOnlySettledStatesAlone(t *testing.T) {
	for _, state := range []string{"Ready", "Assigned/Ready"} {
		t.Run(state, func(t *testing.T) {
			assert.Assert(t, !stratumSIMHostNeedsScout(state))
		})
	}
	for _, state := range []string{"", "HostInitializing/WaitingForDiscovery", "WaitingForCleanup/HostCleanup", "Assigned/WaitingForReboot", "WaitingForRebootToReady", "PollingLockdownStatus", "Failed", "Unknown/Ready"} {
		t.Run(state, func(t *testing.T) {
			assert.Assert(t, stratumSIMHostNeedsScout(state))
		})
	}
}

func TestStratumSIMScoutCertificateIsStableAndExplicitlySimulated(t *testing.T) {
	identity := StratumSIMNICoIdentity{ChassisSerialNumber: "STRATUMSIM-SYS-NICO-DGX-H100-DGX-C3B714BE3A0F6878"}
	first, err := stratumSIMScoutDiscovery(identity, "test-interface")
	assert.NilError(t, err)
	second, err := stratumSIMScoutDiscovery(identity, "test-interface")
	assert.NilError(t, err)
	info := first["info"].(map[string]any)
	assert.Equal(t, info["tpm_ek_certificate"], second["info"].(map[string]any)["tpm_ek_certificate"])
	der, err := base64.StdEncoding.DecodeString(info["tpm_ek_certificate"].(string))
	assert.NilError(t, err)
	cert, err := x509.ParseCertificate(der)
	assert.NilError(t, err)
	assert.Equal(t, cert.Subject.CommonName, "DANTE StratumSIM simulated EK")
	assert.Assert(t, !cert.IsCA)
	assert.Equal(t, first["create_machine"], false)
	identity.ChassisSerialNumber += "-other"
	other, err := stratumSIMScoutDiscovery(identity, "test-interface")
	assert.NilError(t, err)
	assert.Assert(t, other["info"].(map[string]any)["tpm_ek_certificate"] != info["tpm_ek_certificate"])
}

func TestStratumSIMScoutRequiresExplicitOptInAndSimulatorIdentity(t *testing.T) {
	client := NewRemoteClient(nil, "")
	result, err := client.ReconcileStratumSIMHost(context.Background(), nil, StratumSIMHostRequest{})
	assert.NilError(t, err)
	assert.Equal(t, len(result.Actions), 0)
	_, err = client.ReconcileStratumSIMHost(context.Background(), &ClientCertificate{dryRun: true}, StratumSIMHostRequest{Enabled: true, ExpectedMachineID: "expected", BMCIPAddress: "192.168.50.250", DHCPRelayAddress: "192.168.49.1", Identity: StratumSIMNICoIdentity{ChassisSerialNumber: "REAL-HOST", BMCMACAddress: "AA:BB:CC:DD:EE:01"}})
	assert.ErrorContains(t, err, "exact StratumSIM identity")
	result, err = client.ReconcileStratumSIMHost(context.Background(), &ClientCertificate{dryRun: true}, StratumSIMHostRequest{Enabled: true, ExpectedMachineID: "expected", BMCIPAddress: "192.168.50.250", DHCPRelayAddress: "192.168.49.1", Identity: StratumSIMNICoIdentity{ChassisSerialNumber: "STRATUMSIM-HOST", BMCMACAddress: "AA:BB:CC:DD:EE:01"}})
	assert.NilError(t, err)
	assert.Equal(t, result.State, "Ready")
}
