// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func TestDatasetScoutLeaseUsesPhaseDeadlineAndSkipsExistingSessions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cert := &ClientCertificate{}
	req := StratumSIMHostRequest{DatasetNamespace: "stratumsim-dataset-test", ExpectedMachineID: "expected-a"}
	phaseDeadline, _ := ctx.Deadline()
	calls := 0
	acquire := func(got context.Context, request StratumSIMHostRequest) (StratumSIMNativeLease, error) {
		calls++
		deadline, ok := got.Deadline()
		if !ok || !deadline.Equal(phaseDeadline) || time.Until(deadline) < time.Minute {
			t.Fatal("DHCP inherited the one-minute Scout operation budget")
		}
		assert.Equal(t, request.ExpectedMachineID, req.ExpectedMachineID)
		return StratumSIMNativeLease{Address: "198.18.0.5"}, nil
	}
	lease, err := prepareStratumSIMDatasetScoutLease(ctx, cert, req, acquire)
	assert.NilError(t, err)
	assert.Equal(t, lease.Address, "198.18.0.5")
	cert.stratumSIMHosts = map[string]*stratumSIMScoutSession{"expected-a": {expectedID: "expected-a"}}
	lease, err = prepareStratumSIMDatasetScoutLease(ctx, cert, req, acquire)
	assert.NilError(t, err)
	assert.Assert(t, lease == nil)
	req.DatasetNamespace = ""
	lease, err = prepareStratumSIMDatasetScoutLease(ctx, &ClientCertificate{}, req, acquire)
	assert.NilError(t, err)
	assert.Assert(t, lease == nil)
	assert.Equal(t, calls, 1)
}

func TestDatasetScoutLeaseHonorsCancellationAndAcquisitionFailure(t *testing.T) {
	req := StratumSIMHostRequest{DatasetNamespace: "stratumsim-dataset-test", ExpectedMachineID: "expected-a"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := prepareStratumSIMDatasetScoutLease(ctx, &ClientCertificate{}, req, func(context.Context, StratumSIMHostRequest) (StratumSIMNativeLease, error) {
		t.Fatal("started DHCP for cancelled phase")
		return StratumSIMNativeLease{}, nil
	})
	assert.Assert(t, errors.Is(err, context.Canceled))
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	lease, err := prepareStratumSIMDatasetScoutLease(ctx, &ClientCertificate{}, req, func(context.Context, StratumSIMHostRequest) (StratumSIMNativeLease, error) {
		cancel()
		return StratumSIMNativeLease{Address: "198.18.0.5"}, nil
	})
	assert.Assert(t, lease == nil && errors.Is(err, context.Canceled))
	failure := errors.New("lease mismatch")
	lease, err = prepareStratumSIMDatasetScoutLease(context.Background(), &ClientCertificate{}, req, func(context.Context, StratumSIMHostRequest) (StratumSIMNativeLease, error) {
		return StratumSIMNativeLease{}, failure
	})
	assert.Assert(t, lease == nil && errors.Is(err, failure))
}

func TestDatasetInterfaceLookupUsesVerifiedLease(t *testing.T) {
	lease := StratumSIMNativeLease{Address: "198.18.4.25"}
	query := stratumSIMHostInterfaceQuery(StratumSIMHostRequest{DatasetNamespace: "stratumsim-dataset-test"}, lease)
	assert.Equal(t, query["ip"], any(lease.Address))
	assert.Equal(t, len(query), 1)
	assert.Equal(t, len(stratumSIMHostInterfaceQuery(StratumSIMHostRequest{}, lease)), 0)
}

func TestStratumSIMScoutPXEResumeOnlySkipsEnrolledTenantReboot(t *testing.T) {
	assert.Assert(t, !stratumSIMHostRequiresScoutPXE("fm100h-test", "Assigned/WaitingForRebootToReady"))
	assert.Assert(t, stratumSIMHostRequiresScoutPXE("fm100p-test", "Assigned/WaitingForRebootToReady"))
	for _, state := range []string{"HostInitializing/WaitingForDiscovery", "WaitingForCleanup/HostCleanup", "", "Assigned/Unknown"} {
		assert.Assert(t, stratumSIMHostRequiresScoutPXE("fm100h-test", state))
	}
}

func TestDatasetScoutWaitsForCorePlatformConfiguration(t *testing.T) {
	state := "Assigned/HostPlatformConfiguration { platform_config_state: PowerCycle { power_on: false, power_on_retry_count: 0 } }"
	assert.Assert(t, stratumSIMDatasetAwaitingPlatformConfiguration("dataset", "fm100h-test", state))
	assert.Assert(t, !stratumSIMDatasetAwaitingPlatformConfiguration("", "fm100h-test", state))
	assert.Assert(t, !stratumSIMDatasetAwaitingPlatformConfiguration("dataset", "fm100p-test", state))
	for _, state := range []string{"", "Assigned/Unknown", "HostInitializing/WaitingForDiscovery", "WaitingForCleanup/HostCleanup", "Assigned/WaitingForRebootToReady"} {
		assert.Assert(t, !stratumSIMDatasetAwaitingPlatformConfiguration("dataset", "fm100h-test", state))
	}
}

func TestDatasetScoutWaitsOnlyForKnownCoreAllocationPhases(t *testing.T) {
	for _, state := range []string{"Assigned/Init", "Assigned/WaitingForNetworkSegmentToBeReady", "Assigned/WaitingForNetworkConfig", "Assigned/WaitingForStorageConfig", "Assigned/WaitingForExtensionServicesConfig", "Assigned/HostPlatformConfiguration { platform_config_state: CheckHostConfig }"} {
		assert.Assert(t, stratumSIMDatasetAwaitingCore("dataset", "fm100h-test", state), state)
		assert.Assert(t, !stratumSIMDatasetAwaitingCore("", "fm100h-test", state), state)
		assert.Assert(t, !stratumSIMDatasetAwaitingCore("dataset", "fm100p-test", state), state)
	}
	for _, state := range []string{"", "Assigned/Unknown", "Assigned/Failed { details: error }", "HostInitializing/WaitingForDiscovery", "WaitingForCleanup/HostCleanup", "Assigned/WaitingForRebootToReady", "Assigned/BootingWithDiscoveryImage { retry: RetryInfo { count: 0 } }", "Assigned/HostReprovision { reprovision_state: Init }"} {
		assert.Assert(t, !stratumSIMDatasetAwaitingCore("dataset", "fm100h-test", state), state)
	}
}

func TestDatasetPXERefreshRequiresExactIdentityAndKnownState(t *testing.T) {
	for _, mode := range []string{"ready", "tenant-ready", "tenant-reboot", "core-config", "scout-discovery", "scout-cleanup", "scout-release", "unknown", "foreign-id", "foreign-ip", "foreign-mac", "malformed", "refresh-failed", "transport", "standalone", "provisional"} {
		t.Run(mode, func(t *testing.T) {
			req := StratumSIMHostRequest{DatasetNamespace: "dataset", BMCIPAddress: "198.18.0.2", Identity: StratumSIMNICoIdentity{BMCMACAddress: "02:00:00:00:00:01"}}
			machine, snapshotID, ip, mac := "fm100h-test", "fm100h-test", req.BMCIPAddress, req.Identity.BMCMACAddress
			var pxeErr error = &stratumSIMNativePXERejection{state: "boot_fetch_failed", reason: "script must include a boot command"}
			state := "Assigned/Ready"
			switch mode {
			case "ready":
				state = "Ready"
			case "tenant-reboot":
				state = "Assigned/WaitingForRebootToReady"
			case "core-config":
				state = "Assigned/WaitingForNetworkConfig"
			case "scout-discovery":
				state = "HostInitializing/WaitingForDiscovery"
			case "scout-cleanup":
				state = "WaitingForCleanup/HostCleanup"
			case "scout-release":
				state = "Assigned/BootingWithDiscoveryImage { retry: RetryInfo { count: 0 } }"
			case "unknown":
				state = "Assigned/Unknown"
			case "foreign-id":
				snapshotID = "fm100h-other"
			case "foreign-ip":
				ip = "198.18.0.3"
			case "foreign-mac":
				mac = "02:00:00:00:00:02"
			case "transport":
				pxeErr = errors.New("native API unavailable")
			case "standalone":
				req.DatasetNamespace = ""
			case "provisional":
				machine = "fm100p-test"
			}
			calls := 0
			observed, err := refreshStratumSIMDatasetPXEState(context.Background(), req, machine, fmt.Errorf("wrapped: %w", pxeErr), func(context.Context) (json.RawMessage, error) {
				calls++
				if mode == "malformed" {
					return json.RawMessage(`{`), nil
				}
				if mode == "refresh-failed" {
					return nil, errors.New("Core unavailable")
				}
				return json.Marshal(map[string]any{"id": map[string]string{"id": snapshotID}, "state": state, "bmc_info": map[string]string{"ip": ip, "mac": mac}})
			})
			allowed := mode == "ready" || mode == "tenant-ready" || mode == "tenant-reboot" || mode == "core-config"
			if allowed {
				assert.NilError(t, err)
				assert.Equal(t, observed, state)
			} else {
				assert.Assert(t, errors.Is(err, pxeErr), "original PXE failure must be retained")
				assert.Equal(t, observed, "")
			}
			wantCalls := 1
			if mode == "transport" || mode == "standalone" || mode == "provisional" {
				wantCalls = 0
			}
			assert.Equal(t, calls, wantCalls)
		})
	}
}

func TestDatasetScoutReportsReleaseDiscoveryReboot(t *testing.T) {
	state := "Assigned/BootingWithDiscoveryImage { retry: RetryInfo { count: 0 } }"
	assert.Assert(t, stratumSIMHostShouldReportReboot("dataset", state))
	assert.Assert(t, !stratumSIMHostShouldReportReboot("", state))
	for _, state := range []string{"Ready", "Assigned/Ready", "Assigned/Unknown", "WaitingForCleanup/HostCleanup", "Assigned/HostPlatformConfiguration { platform_config_state: CheckHostConfig }"} {
		assert.Assert(t, !stratumSIMHostShouldReportReboot("dataset", state))
	}
	for _, state := range []string{"HostInitializing/Discovered", "Assigned/WaitingForRebootToReady"} {
		assert.Assert(t, stratumSIMHostShouldReportReboot("", state))
	}
}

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

func TestStratumSIMScoutPerHostIdentityPreservesH100Defaults(t *testing.T) {
	legacy, err := stratumSIMScoutDiscovery(StratumSIMNICoIdentity{}, "iface-old")
	assert.NilError(t, err)
	old := legacy["info"].(map[string]any)
	assert.Equal(t, old["machine_arch"], "X86_64")
	assert.Equal(t, old["dmi_data"].(map[string]string)["product_name"], "DGX H100")
	for _, mac := range []string{"02:00:00:01:00:01", "02:00:00:01:00:02"} {
		identity := StratumSIMNICoIdentity{HostMACAddress: mac, MachineArchitecture: "AARCH64", ProductName: "VeraRubin", ChassisSerialNumber: "STRATUMSIM-" + mac}
		discovery, err := stratumSIMScoutDiscovery(identity, "iface-"+mac)
		assert.NilError(t, err)
		info := discovery["info"].(map[string]any)
		assert.Equal(t, info["machine_arch"], "AARCH64")
		assert.Equal(t, info["machine_type"], "aarch64")
		assert.Equal(t, info["dmi_data"].(map[string]string)["product_name"], "VeraRubin")
		assert.Equal(t, info["network_interfaces"].([]any)[0].(map[string]any)["mac_address"], mac)
		assert.Equal(t, discovery["create_machine"], false)
	}
	for _, identity := range []StratumSIMNICoIdentity{{MachineArchitecture: "AARCH64"}, {MachineArchitecture: "unknown"}, {HostMACAddress: "invalid"}} {
		_, err := stratumSIMScoutDiscovery(identity, "iface")
		assert.Assert(t, err != nil)
	}
}

func TestStratumSIMScoutClearsEveryIndependentSession(t *testing.T) {
	first, second := &ClientCertificate{privateKeyPEM: []byte("first")}, &ClientCertificate{privateKeyPEM: []byte("second")}
	cert := &ClientCertificate{stratumSIMHosts: map[string]*stratumSIMScoutSession{
		"expected-a": {expectedID: "expected-a", machineID: "host-a", certificate: first},
		"expected-b": {expectedID: "expected-b", machineID: "host-b", certificate: second},
	}}
	cert.clear()
	assert.Equal(t, len(first.privateKeyPEM), 0)
	assert.Equal(t, len(second.privateKeyPEM), 0)
	assert.Equal(t, len(cert.stratumSIMHosts), 0)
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
