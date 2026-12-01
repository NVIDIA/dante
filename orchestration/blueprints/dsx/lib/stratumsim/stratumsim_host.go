// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// StratumSIMHostRequest explicitly opts one simulator into scout protocol
// emulation. It must never be used to report actions for physical hardware.
type StratumSIMHostRequest struct {
	Enabled           bool
	ExpectedMachineID string
	BMCIPAddress      string
	DHCPRelayAddress  string
	NativeEndpoint    string
	SimulatorLabel    string
	HostNetworkCIDR   string
	HostNetworkName   string
	DatasetNamespace  string
	DatasetSHA256     string
	Identity          StratumSIMNICoIdentity
}

type StratumSIMHostResult struct {
	MachineID string   `json:"machine_id"`
	State     string   `json:"state"`
	Actions   []string `json:"simulated_actions"`
}

type stratumSIMScoutSession struct {
	machineID   string
	expectedID  string
	certificate *ClientCertificate
	connection  *grpc.ClientConn
	expiresAt   time.Time
}

// GetForgeNetworkSegments reads site networks to validate the simulator's DHCP
// relay. It does not create networks or select an unapproved address range.
func (c Client) GetForgeNetworkSegments(ctx context.Context, certificate *ClientCertificate) (json.RawMessage, error) {
	if certificate == nil {
		return nil, fmt.Errorf("network observation requires a certificate")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return json.RawMessage(`{"network_segments":[]}`), dante_exec.RecordActionEvent("nico observe Forge networks", nil)
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		ids, err := invokeStratumSIMHostJSON(callCtx, connection, service, "FindNetworkSegmentIds", map[string]any{})
		if err != nil {
			return err
		}
		segments, err := invokeStratumSIMHostJSON(callCtx, connection, service, "FindNetworkSegmentsByIds", ids)
		if err != nil {
			return err
		}
		result, err = json.Marshal(segments)
		return err
	})
	return result, err
}

// WaitForStratumSIMExpectedMachine waits for Site Agent's asynchronous REST
// projection of a Forge registration. It retries reads only, never registration.
func (s *MachineFlowSession) WaitForStratumSIMExpectedMachine(ctx context.Context, id string, interval time.Duration) (nico.ExpectedMachine, error) {
	if interval <= 0 {
		return nico.ExpectedMachine{}, fmt.Errorf("StratumSIM Expected Machine poll interval must be positive")
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		expected, _, err := s.GetExpectedMachine(ctx, id)
		if err == nil {
			if expected.ID != id {
				return nico.ExpectedMachine{}, fmt.Errorf("NICo REST returned a different Expected Machine identity")
			}
			return expected, nil
		}
		if !nico.IsRetryableMachineFlowReadError(err) {
			return nico.ExpectedMachine{}, err
		}
		select {
		case <-ctx.Done():
			return nico.ExpectedMachine{}, fmt.Errorf("wait for StratumSIM Expected Machine REST projection: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

// ReconcileStratumSIMHost emulates one scout iteration for an exact simulator
// identity. NICo remains responsible for discovery promotion and lifecycle
// transitions. No TPM attestation, real boot, or physical erasure is claimed.
func (c Client) ReconcileStratumSIMHost(ctx context.Context, certificate *ClientCertificate, req StratumSIMHostRequest) (StratumSIMHostResult, error) {
	result := StratumSIMHostResult{}
	if !req.Enabled {
		return result, nil
	}
	if certificate == nil || req.ExpectedMachineID == "" || !strings.HasPrefix(req.Identity.ChassisSerialNumber, "STRATUMSIM-") || !nico.ValidMACAddress(req.Identity.BMCMACAddress) || net.ParseIP(req.BMCIPAddress) == nil || net.ParseIP(req.DHCPRelayAddress) == nil {
		return result, fmt.Errorf("simulated scout requires an exact StratumSIM identity, Expected Machine, BMC IP, and DHCP relay")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		err := dante_exec.RecordActionEvent("nico simulate StratumSIM scout lifecycle", map[string]any{"expected_machine_id": req.ExpectedMachineID, "bmc_mac_address": req.Identity.BMCMACAddress, "simulated": true})
		return StratumSIMHostResult{MachineID: "dry-run-core-machine-1", State: "Ready", Actions: []string{"dry-run-scout"}}, err
	}
	var links []nico.LinkedExpectedMachine
	var err error
	if c.datasetLinks != nil {
		if link, ok := c.datasetLinks[req.ExpectedMachineID]; ok {
			links = []nico.LinkedExpectedMachine{link}
		}
	} else {
		links, err = c.GetExpectedMachineLinks(ctx, certificate, nico.ExpectedMachineLinksRequest{ExpectedMachines: []nico.ExpectedMachineLinkIdentity{{ExpectedMachineID: req.ExpectedMachineID}}})
	}
	if err != nil {
		return result, err
	}
	if len(links) != 1 {
		return result, fmt.Errorf("simulated scout requires one exact Expected Machine link")
	}
	link := links[0]
	if !strings.EqualFold(link.BMCMACAddress, req.Identity.BMCMACAddress) || link.ChassisSerialNumber != req.Identity.ExpectedSerialNumber || link.ExploredEndpointAddress != req.BMCIPAddress {
		return result, fmt.Errorf("simulated scout identity does not match NICo's linked endpoint")
	}
	if link.MachineID == "" {
		return result, nil
	}
	result.MachineID = link.MachineID
	snapshot, err := c.stratumSIMHostSnapshot(ctx, certificate, link.MachineID)
	if err != nil {
		return result, err
	}
	var machine struct {
		State   string `json:"state"`
		BMCInfo struct {
			IP  string `json:"ip"`
			MAC string `json:"mac"`
		} `json:"bmc_info"`
	}
	if err = json.Unmarshal(snapshot, &machine); err != nil {
		return result, err
	}
	result.State = machine.State
	if machine.BMCInfo.IP != req.BMCIPAddress || !strings.EqualFold(machine.BMCInfo.MAC, req.Identity.BMCMACAddress) {
		return result, fmt.Errorf("refusing simulated scout for mismatched Machine BMC")
	}
	// A retry has a fresh certificate and no process-local Scout session.
	// These exact settled states require no Scout action. Re-enrolling here
	// would incorrectly validate the tenant's PXE response as a Scout image.
	if !stratumSIMHostNeedsScout(machine.State) {
		return result, nil
	}
	// A pod replacement resets the DANTE compatibility state. Reapply only
	// the exact disable operation NICo is already polling for, through NICo's
	// own Redfish API path; never rewrite the machine's lifecycle state.
	if strings.Contains(machine.State, "PollingLockdownStatus") && strings.Contains(machine.State, "mode: Disable") {
		target, err := normalizeForgeAdminTarget("", "", 0, "")
		if err != nil {
			return result, err
		}
		err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
			_, err := invokeStratumSIMHostJSON(callCtx, connection, service, "Lockdown", map[string]any{
				"bmc_endpoint_request": map[string]any{"ip_address": req.BMCIPAddress}, "action": "DISABLE",
			})
			return err
		})
		if err == nil {
			result.Actions = append(result.Actions, "ReapplyRequestedLockdownDisable")
		}
		return result, err
	}
	// Core configures the host through Redfish before entering Scout cleanup.
	// Its PXE endpoint deliberately has no Scout boot image in this phase.
	// A dataset retry/release must wait, without changing state or claiming a
	// successful boot. Keep the standalone host's existing behavior unchanged.
	if stratumSIMDatasetAwaitingCore(req.DatasetNamespace, link.MachineID, machine.State) {
		return result, nil
	}
	if !strings.Contains(machine.State, "WaitingForDiscovery") && strings.HasPrefix(link.MachineID, "fm100p") {
		return result, nil
	}
	// Dataset DHCP can queue behind other hosts. Use the phase context here,
	// before withForgeAdmin starts its one-minute Scout operation deadline.
	lease, err := prepareStratumSIMDatasetScoutLease(ctx, certificate, req, func(ctx context.Context, req StratumSIMHostRequest) (StratumSIMNativeLease, error) {
		if lease, ok := c.datasetLeases[req.ExpectedMachineID]; ok {
			_, usable, err := matchStratumSIMDatasetLease(map[string]StratumSIMNativeLease{req.SimulatorLabel: lease}, req)
			if err != nil {
				return StratumSIMNativeLease{}, err
			}
			if usable {
				return lease, nil
			}
		}
		return c.EnsureStratumSIMDatasetHostLease(ctx, req)
	})
	if err != nil {
		return result, err
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return result, err
	}
	err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		idValue := func(id string) map[string]any { return map[string]any{"machine_id": map[string]string{"id": id}} }
		certificate.stratumSIMHostsMu.Lock()
		session := certificate.stratumSIMHosts[req.ExpectedMachineID]
		certificate.stratumSIMHostsMu.Unlock()
		if session != nil && (session.expectedID != req.ExpectedMachineID || session.machineID != link.MachineID) {
			return fmt.Errorf("simulated scout session no longer matches the linked machine")
		}
		if session == nil {
			var ifaceID string
			var err error
			requireScoutPXE := stratumSIMHostRequiresScoutPXE(link.MachineID, machine.State)
			if lease != nil {
				ifaceID, err = c.stratumSIMInterfaceForLease(callCtx, connection, service, link.MachineID, req, requireScoutPXE, *lease)
			} else {
				ifaceID, err = c.stratumSIMDHCPInterface(callCtx, connection, service, link.MachineID, req, requireScoutPXE)
			}
			if err != nil {
				return err
			}
			if ifaceID == "" {
				result.Actions = append(result.Actions, "DHCPDiscoverSent")
				return nil
			}
			info, err := stratumSIMScoutDiscovery(req.Identity, ifaceID)
			if err != nil {
				return err
			}
			anonymous, err := stratumSIMProtocolConnection(connection, target.serverName, certificate, nil)
			if err != nil {
				return err
			}
			defer anonymous.Close()
			discovery, err := invokeStratumSIMHostJSON(callCtx, anonymous, service, "DiscoverMachine", info)
			if err != nil {
				return err
			}
			var discovered struct {
				ID string `json:"id"`
			}
			if err = json.Unmarshal(discovery["machine_id"], &discovered); err != nil {
				return err
			}
			if discovered.ID == "" {
				return fmt.Errorf("StratumSIM discovery omitted Machine id")
			}
			result.MachineID = discovered.ID
			var issued struct {
				PublicKey  []byte `json:"public_key"`
				PrivateKey []byte `json:"private_key"`
				IssuingCA  []byte `json:"issuing_ca"`
			}
			if err = json.Unmarshal(discovery["machine_certificate"], &issued); err != nil {
				return fmt.Errorf("decode scout enrollment certificate")
			}
			session = &stratumSIMScoutSession{machineID: discovered.ID, expectedID: req.ExpectedMachineID, certificate: &ClientCertificate{certificatePEM: issued.PublicKey, privateKeyPEM: issued.PrivateKey, issuingCAPEM: issued.IssuingCA}}
			certificate.stratumSIMHostsMu.Lock()
			if certificate.stratumSIMHosts == nil {
				certificate.stratumSIMHosts = map[string]*stratumSIMScoutSession{}
			}
			certificate.stratumSIMHosts[req.ExpectedMachineID] = session
			certificate.stratumSIMHostsMu.Unlock()
			result.Actions = append(result.Actions, "DiscoverMachine")
		}
		scout, err := session.scoutConnection(connection, target.serverName, certificate, c.datasetSession != nil)
		if err != nil {
			return err
		}
		if c.datasetSession == nil {
			defer scout.Close() // Preserve the single-host transport lifetime.
		}
		call := func(method string, values any) (map[string]json.RawMessage, error) {
			return invokeStratumSIMHostJSON(callCtx, scout, service, method, values)
		}
		control, err := call("ForgeAgentControl", idValue(result.MachineID))
		if err != nil {
			return err
		}
		if _, ok := control["discovery"]; ok {
			if _, err = call("DiscoveryCompleted", idValue(result.MachineID)); err != nil {
				return err
			}
			result.Actions = append(result.Actions, "DiscoveryCompleted")
		} else if _, ok := control["reset"]; ok {
			cleanup := idValue(result.MachineID)
			cleanup["result"] = "OK"
			for _, step := range []string{"nvme", "ram", "mem_overwrite", "ib", "hdd"} {
				cleanup[step] = map[string]string{"result": "OK", "message": "DANTE StratumSIM simulation: no physical media operation"}
			}
			if _, err = call("CleanupMachineCompleted", cleanup); err != nil {
				return err
			}
			result.Actions = append(result.Actions, "CleanupMachineCompleted")
		} else {
			for _, unsupported := range []string{"measure", "machine_validation", "firmware_upgrade", "mlx_action", "rebuild"} {
				if _, ok := control[unsupported]; ok {
					return fmt.Errorf("StratumSIM scout cannot execute %s; no successful completion was reported", unsupported)
				}
			}
		}
		if stratumSIMHostShouldReportReboot(req.DatasetNamespace, machine.State) {
			if _, err = call("RebootCompleted", idValue(result.MachineID)); err != nil {
				return err
			}
			result.Actions = append(result.Actions, "RebootCompleted")
		}
		return nil
	})
	if err != nil {
		state, refreshErr := refreshStratumSIMDatasetPXEState(ctx, req, link.MachineID, err, func(ctx context.Context) (json.RawMessage, error) {
			// Deliberately bypass the pass-wide snapshot after a PXE rejection.
			return c.GetForgeMachineSnapshot(ctx, certificate, link.MachineID)
		})
		if refreshErr == nil {
			log.Info("Dataset Scout deferred after PXE state refresh", "machine_id", link.MachineID, "previous_state", result.State, "state", state)
			result.State = state
		}
		err = refreshErr
	}
	return result, err
}

// A failed fetch is not proof of a successful Scout boot. If Core has moved to
// a known non-Scout phase, defer to the next bounded lifecycle pass instead of
// restarting dataset enrollment. Unknown states and identity mismatches fail.
func refreshStratumSIMDatasetPXEState(ctx context.Context, req StratumSIMHostRequest, machineID string, pxeErr error, refresh func(context.Context) (json.RawMessage, error)) (string, error) {
	var rejection *stratumSIMNativePXERejection
	if req.DatasetNamespace == "" || !strings.HasPrefix(machineID, "fm100h") || !errors.As(pxeErr, &rejection) {
		return "", pxeErr
	}
	if err := ctx.Err(); err != nil {
		return "", errors.Join(pxeErr, err)
	}
	snapshot, err := refresh(ctx)
	if err != nil {
		return "", errors.Join(pxeErr, err)
	}
	var machine struct {
		ID struct {
			ID string `json:"id"`
		} `json:"id"`
		State   string `json:"state"`
		BMCInfo struct {
			IP  string `json:"ip"`
			MAC string `json:"mac"`
		} `json:"bmc_info"`
	}
	if err = json.Unmarshal(snapshot, &machine); err != nil {
		return "", errors.Join(pxeErr, err)
	}
	if machine.ID.ID != machineID || machine.BMCInfo.IP != req.BMCIPAddress || !strings.EqualFold(machine.BMCInfo.MAC, req.Identity.BMCMACAddress) {
		return "", errors.Join(pxeErr, fmt.Errorf("PXE state refresh returned a mismatched Machine identity"))
	}
	if !stratumSIMHostNeedsScout(machine.State) || !stratumSIMHostRequiresScoutPXE(machineID, machine.State) || stratumSIMDatasetAwaitingCore(req.DatasetNamespace, machineID, machine.State) {
		return machine.State, nil
	}
	return "", pxeErr
}

func (s *stratumSIMScoutSession) scoutConnection(admin grpc.ClientConnInterface, serverName string, certificate *ClientCertificate, reuse bool) (*grpc.ClientConn, error) {
	// Dataset passes are joined and never overlap; each host has one worker.
	if reuse && s.connection != nil {
		if !s.expiresAt.After(time.Now()) {
			s.connection.Close()
			s.connection = nil
			return nil, fmt.Errorf("enrolled Scout certificate expired; refusing connection reuse")
		}
		return s.connection, nil
	}
	conn, err := stratumSIMProtocolConnection(admin, serverName, certificate, s.certificate)
	if err == nil && reuse {
		block, _ := pem.Decode(s.certificate.certificatePEM)
		if block == nil {
			conn.Close()
			return nil, fmt.Errorf("invalid enrolled Scout certificate")
		}
		leaf, parseErr := x509.ParseCertificate(block.Bytes)
		if parseErr != nil || !leaf.NotAfter.After(time.Now()) {
			conn.Close()
			return nil, fmt.Errorf("invalid or expired enrolled Scout certificate")
		}
		s.expiresAt = leaf.NotAfter
		s.connection = conn
	}
	return conn, err
}

func (c Client) stratumSIMHostSnapshot(ctx context.Context, certificate *ClientCertificate, machineID string) (json.RawMessage, error) {
	if c.datasetSnapshots != nil {
		if snapshot, ok := c.datasetSnapshots[machineID]; ok {
			return snapshot, nil
		}
		return nil, fmt.Errorf("dataset snapshot omitted exact machine %s", machineID)
	}
	return c.GetForgeMachineSnapshot(ctx, certificate, machineID)
}

func stratumSIMHostNeedsScout(state string) bool {
	return state != "Ready" && state != "Assigned/Ready"
}

func stratumSIMDatasetAwaitingPlatformConfiguration(namespace, machineID, state string) bool {
	return namespace != "" && strings.HasPrefix(machineID, "fm100h") && strings.HasPrefix(state, "Assigned/HostPlatformConfiguration {")
}

func stratumSIMDatasetAwaitingCore(namespace, machineID, state string) bool {
	if namespace == "" || !strings.HasPrefix(machineID, "fm100h") {
		return false
	}
	if stratumSIMDatasetAwaitingPlatformConfiguration(namespace, machineID, state) {
		return true
	}
	// These allocation phases configure services in Core and do not serve
	// Scout PXE. Do not generalize to Assigned/*: release/reprovision boots
	// still require Scout and unknown/failed states must not be hidden.
	switch state {
	case "Assigned/Init", "Assigned/WaitingForNetworkSegmentToBeReady", "Assigned/WaitingForNetworkConfig", "Assigned/WaitingForStorageConfig", "Assigned/WaitingForExtensionServicesConfig":
		return true
	default:
		return false
	}
}

func stratumSIMHostShouldReportReboot(namespace, state string) bool {
	return strings.Contains(state, "Discovered") || strings.Contains(state, "WaitingForRebootToReady") ||
		(namespace != "" && strings.HasPrefix(state, "Assigned/BootingWithDiscoveryImage {"))
}

func prepareStratumSIMDatasetScoutLease(ctx context.Context, certificate *ClientCertificate, req StratumSIMHostRequest, acquire func(context.Context, StratumSIMHostRequest) (StratumSIMNativeLease, error)) (*StratumSIMNativeLease, error) {
	if req.DatasetNamespace == "" {
		return nil, nil // Preserve single-host preparation and timeout behavior.
	}
	certificate.stratumSIMHostsMu.Lock()
	session := certificate.stratumSIMHosts[req.ExpectedMachineID]
	certificate.stratumSIMHostsMu.Unlock()
	if session != nil {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lease, err := acquire(ctx, req)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &lease, nil
}

func invokeStratumSIMHostJSON(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, name string, values any) (map[string]json.RawMessage, error) {
	method := service.Methods().ByName(protoreflect.Name(name))
	if method == nil {
		return nil, fmt.Errorf("the Forge service is missing %s", name)
	}
	data, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	request := dynamicpb.NewMessage(method.Input())
	if err = protojson.Unmarshal(data, request); err != nil {
		return nil, fmt.Errorf("encode %s: %w", name, err)
	}
	response := dynamicpb.NewMessage(method.Output())
	if err = connection.Invoke(ctx, "/"+string(service.FullName())+"/"+name, request, response); err != nil {
		return nil, fmt.Errorf("simulated scout %s: %w", name, err)
	}
	data, err = (protojson.MarshalOptions{UseProtoNames: true}).Marshal(response)
	if err != nil {
		return nil, err
	}
	var result map[string]json.RawMessage
	err = json.Unmarshal(data, &result)
	return result, err
}

// Bootstrap uses anonymous TLS; subsequent scout calls use only the certificate
// returned by DiscoverMachine. Neither path borrows a service identity or alters RBAC.
func stratumSIMProtocolConnection(admin grpc.ClientConnInterface, serverName string, trust, identity *ClientCertificate) (*grpc.ClientConn, error) {
	connection, ok := admin.(*grpc.ClientConn)
	if !ok {
		return nil, fmt.Errorf("scout requires a concrete Forge connection")
	}
	config, err := trust.tlsConfig(serverName, false)
	if err != nil {
		return nil, err
	}
	if identity != nil {
		pair, err := tls.X509KeyPair(identity.certificatePEM, identity.privateKeyPEM)
		if err != nil {
			return nil, fmt.Errorf("invalid enrolled scout certificate")
		}
		config.Certificates = []tls.Certificate{pair}
	}
	return grpc.NewClient(connection.Target(), grpc.WithTransportCredentials(credentials.NewTLS(config)))
}

// An already enrolled host waiting for its tenant reboot serves the tenant's
// iPXE script, not Scout. On resume, retain all identity/lease/interface checks
// but do not require that tenant script to validate as a Scout boot image.
func stratumSIMHostRequiresScoutPXE(machineID, state string) bool {
	return !strings.HasPrefix(machineID, "fm100h") || state != "Assigned/WaitingForRebootToReady"
}

func (c Client) stratumSIMDHCPInterface(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, machineID string, req StratumSIMHostRequest, requireScoutPXE bool) (string, error) {
	mac, _, _, _, err := stratumSIMScoutHardware(req.Identity)
	if err != nil {
		return "", err
	}
	network := req.HostNetworkName
	if network == "" {
		network = stratumSIMNativeNetwork
	}
	var lease StratumSIMNativeLease
	if req.DatasetNamespace != "" {
		lease, err = c.EnsureStratumSIMDatasetHostLease(ctx, req)
	} else {
		lease, err = c.EnsureStratumSIMNativeHostLease(ctx, req.NativeEndpoint, req.SimulatorLabel, req.HostNetworkCIDR, network, mac)
	}
	if err != nil {
		return "", err
	}
	return c.stratumSIMInterfaceForLease(ctx, connection, service, machineID, req, requireScoutPXE, lease)
}

func (c Client) stratumSIMInterfaceForLease(ctx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor, machineID string, req StratumSIMHostRequest, requireScoutPXE bool, lease StratumSIMNativeLease) (string, error) {
	response, err := invokeStratumSIMHostJSON(ctx, connection, service, "FindInterfaces", stratumSIMHostInterfaceQuery(req, lease))
	if err != nil {
		return "", err
	}
	var interfaces []struct {
		ID struct {
			Value string `json:"value"`
		} `json:"id"`
		MachineID struct {
			ID string `json:"id"`
		} `json:"machine_id"`
		MAC       string   `json:"mac_address"`
		Addresses []string `json:"address"`
	}
	if err = json.Unmarshal(response["interfaces"], &interfaces); err != nil {
		return "", err
	}
	for _, iface := range interfaces {
		if !strings.EqualFold(iface.MAC, lease.MAC) {
			continue
		}
		if iface.MachineID.ID != machineID {
			return "", fmt.Errorf("simulated host MAC belongs to another machine")
		}
		for _, address := range iface.Addresses {
			if address == lease.Address {
				if requireScoutPXE {
					if err = c.ValidateStratumSIMNativePXE(ctx, req.NativeEndpoint, req.SimulatorLabel); err != nil {
						return "", err
					}
				}
				return iface.ID.Value, nil
			}
		}
		return "", fmt.Errorf("native DHCP lease differs from NICo interface address")
	}
	return "", fmt.Errorf("native DHCP lease has no corresponding NICo host interface")
}

func stratumSIMHostInterfaceQuery(req StratumSIMHostRequest, lease StratumSIMNativeLease) map[string]any {
	if req.DatasetNamespace != "" {
		// The NICo-ACKed lease is already verified. Fetch only its interface
		// instead of transferring every site's interfaces for every tray.
		return map[string]any{"ip": lease.Address}
	}
	return map[string]any{}
}

func stratumSIMScoutDiscovery(identity StratumSIMNICoIdentity, interfaceID string) (map[string]any, error) {
	mac, architecture, machineType, product, err := stratumSIMScoutHardware(identity)
	if err != nil {
		return nil, err
	}
	// This reproducible, self-signed test certificate provides a stable simulated
	// identity for NICo's required EK field. It is not hardware-backed, is never
	// registered as a trusted CA, and is not evidence of TPM attestation.
	seed := sha256.Sum256([]byte("DANTE StratumSIM simulated EK v1:" + identity.ChassisSerialNumber))
	key := ed25519.NewKeyFromSeed(seed[:])
	template := &x509.Certificate{SerialNumber: new(big.Int).SetBytes(seed[:16]), Subject: pkix.Name{CommonName: "DANTE StratumSIM simulated EK", Organization: []string{"DANTE lab simulation only"}}, NotBefore: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC), KeyUsage: x509.KeyUsageDigitalSignature}
	cert, err := x509.CreateCertificate(nil, template, template, key.Public(), key)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"machine_interface_id": map[string]string{"value": interfaceID}, "create_machine": false,
		"discovery_reporter": "MACHINE_DISCOVERY_REPORTER_SCOUT", "discovery_reporter_version": "dante-stratumsim-simulated-scout-v1",
		"info": map[string]any{"machine_type": machineType, "machine_arch": architecture, "tpm_ek_certificate": base64.StdEncoding.EncodeToString(cert),
			"dmi_data":           map[string]string{"product_serial": identity.ChassisSerialNumber, "chassis_serial": identity.ExpectedSerialNumber, "product_name": product, "sys_vendor": "NVIDIA"},
			"network_interfaces": []any{map[string]any{"mac_address": mac}},
		},
	}, nil
}

// Empty fields retain the single-H100 contract. Dataset callers must supply
// their own MAC and explicit architecture/product, never reuse the singleton.
func stratumSIMScoutHardware(identity StratumSIMNICoIdentity) (mac, architecture, machineType, product string, err error) {
	mac, architecture, product = identity.HostMACAddress, identity.MachineArchitecture, identity.ProductName
	if mac == "" {
		mac = StratumSIMHostMACAddress
	}
	if !nico.ValidMACAddress(mac) {
		return "", "", "", "", fmt.Errorf("invalid simulated Scout host MAC")
	}
	if architecture == "" {
		architecture = "X86_64"
	}
	switch architecture {
	case "X86_64":
		machineType = "x86_64"
		if product == "" {
			product = "DGX H100"
		}
	case "AARCH64":
		machineType = "aarch64"
		if product == "" || identity.HostMACAddress == "" {
			return "", "", "", "", fmt.Errorf("ARM simulator requires its own product and host MAC")
		}
	default:
		return "", "", "", "", fmt.Errorf("unsupported simulated Scout architecture %q", architecture)
	}
	return mac, architecture, machineType, product, nil
}

// GetForgeMachineSnapshot observes a single host, including its discovered
// hardware and interfaces. It never returns machine credentials.
func (c Client) GetForgeMachineSnapshot(ctx context.Context, certificate *ClientCertificate, machineID string) (json.RawMessage, error) {
	if certificate == nil || machineID == "" {
		return nil, fmt.Errorf("observe Forge host requires a certificate and Machine id")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		if err := dante_exec.RecordActionEvent("nico forge observe host snapshot", map[string]any{"machine_id": machineID}); err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"id": map[string]string{"id": machineID}, "state": "Ready"})
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = c.withForgeAdmin(ctx, certificate, target, func(callCtx context.Context, connection grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		response, err := nico.InvokeDynamicUnaryResponse(callCtx, connection, service, nico.ForgeFindMachinesByIDsMethod, map[protoreflect.Name]any{
			"machine_ids": []map[protoreflect.Name]any{{"id": machineID}}, "include_history": false,
		})
		if err != nil {
			return err
		}
		_, found, err := nico.ForgeMachineStateFromDynamic(response, machineID)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("requested Forge Machine %s not found", machineID)
		}
		machine := response.Get(response.Descriptor().Fields().ByName("machines")).List().Get(0).Message()
		result, err = (protojson.MarshalOptions{UseProtoNames: true}).Marshal(machine.Interface())
		return err
	})
	return result, err
}

// SimulatedScoutDiscovery builds the established synthetic Scout identity for a
// source-owned interface. The sidecar retains the returned machine credential.
func SimulatedScoutDiscovery(identity StratumSIMNICoIdentity, interfaceID string) (map[string]any, error) {
	payload, err := stratumSIMScoutDiscovery(identity, interfaceID)
	if err != nil {
		return nil, err
	}
	// The in-process sidecar validator consumes the same JSON-native map
	// shape as HTTP admission. Preserve the legacy builder's typed maps.
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var normalized map[string]any
	if err := json.Unmarshal(encoded, &normalized); err != nil {
		return nil, err
	}
	return normalized, nil
}
