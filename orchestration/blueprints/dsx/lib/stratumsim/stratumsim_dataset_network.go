// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"strings"

	"github.com/google/uuid"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// StratumSIMDatasetNetworkRequest adds boot interfaces to the original dataset,
// never substitutes the singleton H100 profile or starts unselected equipment.
type StratumSIMDatasetNetworkRequest struct {
	Network  StratumSIMNativeNetworkRequest
	Manifest *dataset.Manifest
	Model    *dataset.Model
}

// SizeStratumSIMDatasetPrefix preserves the configured base and expands only
// when the selected host count cannot fit. Live overlap/ownership checks remain
// mandatory before installing any route or NICo network.
func SizeStratumSIMDatasetPrefix(cidr string, hosts int) (string, error) {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil || !prefix.Addr().Is4() || prefix != prefix.Masked() || hosts < 1 || prefix.Bits() < 20 || prefix.Bits() > 28 {
		return "", fmt.Errorf("dataset network requires a canonical IPv4 /20 through /28 and a positive host count")
	}
	bits := prefix.Bits()
	for bits >= 20 && hosts > (1<<(32-bits))-7 {
		bits--
	}
	if bits < 20 {
		return "", fmt.Errorf("dataset exceeds the supported /20 host capacity")
	}
	expanded := netip.PrefixFrom(prefix.Addr(), bits)
	if expanded != expanded.Masked() {
		return "", fmt.Errorf("dataset network base %s is not aligned for required /%d; select a fresh non-overlapping aligned network", prefix.Addr(), bits)
	}
	return expanded.String(), nil
}

func stratumSIMDatasetNetworkPayload(req StratumSIMDatasetNetworkRequest, pxe string) (json.RawMessage, string, error) {
	if req.Manifest == nil || req.Model == nil || len(req.Manifest.Payload) == 0 || net.ParseIP(pxe) == nil {
		return nil, "", fmt.Errorf("dataset native networking requires the source payload, model and PXE endpoint")
	}
	if err := validateStratumSIMNativeNetwork(req.Network); err != nil {
		return nil, "", err
	}
	if !validKubernetesName(req.Network.NetworkName) {
		return nil, "", fmt.Errorf("dataset host network requires its own stable name")
	}
	var config map[string]any
	if err := json.Unmarshal(req.Manifest.Payload, &config); err != nil {
		return nil, "", err
	}
	if networks, ok := config["management_networks"].([]any); ok && len(networks) > 0 {
		return nil, "", fmt.Errorf("refusing to replace source-declared management networks")
	}
	hosts := map[string]dataset.Device{}
	macs := map[string]bool{}
	for _, d := range req.Model.Devices {
		if d.Role == "host" {
			_, duplicate := hosts[d.Label]
			id, uuidErr := uuid.Parse(d.SystemUUID)
			if d.Type != "vera-rubin-compute-tray" || !validKubernetesName(d.Label) || !nico.ValidMACAddress(d.HostMAC) || macs[strings.ToLower(d.HostMAC)] || duplicate || uuidErr != nil || id == uuid.Nil {
				return nil, "", fmt.Errorf("unsupported or duplicate dataset boot identity")
			}
			hosts[d.Label] = d
			macs[strings.ToLower(d.HostMAC)] = true
		}
	}
	prefix, _ := netip.ParsePrefix(req.Network.CIDR)
	if len(hosts) == 0 || len(hosts) > (1<<(32-prefix.Bits()))-7 {
		return nil, "", fmt.Errorf("selected dataset hosts do not fit the native DHCP subnet")
	}
	profile := stratumSIMNativeProfile(req.Network, "", pxe)
	network := profile["management_networks"].([]any)[1].(map[string]any)
	network["label"] = req.Network.NetworkName
	config["management_networks"] = []any{network}
	equipment, ok := config["equipment"].([]any)
	if !ok {
		return nil, "", fmt.Errorf("missing source equipment")
	}
	found := 0
	for _, item := range equipment {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, "", fmt.Errorf("invalid source equipment")
		}
		label, _ := entry["label"].(string)
		d, selected := hosts[label]
		if !selected {
			continue
		}
		if entry["type"] != d.Type {
			return nil, "", fmt.Errorf("dataset host type differs from source for %s", label)
		}
		if prior, ok := entry["management_interfaces"].([]any); ok && len(prior) > 0 {
			return nil, "", fmt.Errorf("refusing to replace source interfaces for %s", label)
		}
		found++
		single := stratumSIMNativeProfile(req.Network, "", pxe)["equipment"].([]any)[0].(map[string]any)
		boot := single["management_interfaces"].([]any)[1].(map[string]any)
		boot["network"], boot["mac"] = req.Network.NetworkName, d.HostMAC
		boot["assignment"].(map[string]any)["vendor_class"] = "HTTPClient:Arch:00019:UNDI:003001"
		bootPXE := boot["pxe"].(map[string]any)
		bootPXE["uuid"], bootPXE["architecture_code"], bootPXE["buildarch"] = d.SystemUUID, 19, "arm64"
		entry["management_interfaces"] = []any{boot}
	}
	if found != len(hosts) {
		return nil, "", fmt.Errorf("dataset boot identities do not all exist in source")
	}
	identities := map[string][]string{}
	for label, host := range hosts {
		identities[label] = []string{host.HostMAC, host.SystemUUID}
	}
	fingerprint, _ := json.Marshal(struct {
		Network any
		Hosts   map[string][]string
	}{network, identities})
	marker := fmt.Sprintf("DANTE-NATIVE-HOSTS-v1:%x", sha256.Sum256(fingerprint))
	metadata, ok := config["metadata"].(map[string]any)
	if !ok {
		return nil, "", fmt.Errorf("missing dataset provenance")
	}
	description, _ := metadata["description"].(string)
	suffix := "\n" + stratumSIMDatasetMarker(*req.Manifest)
	if !strings.HasSuffix(description, suffix) {
		return nil, "", fmt.Errorf("dataset provenance mismatch")
	}
	metadata["description"] = strings.TrimSuffix(description, suffix) + "\n" + marker + suffix
	raw, err := json.Marshal(config)
	return raw, marker, err
}

// PrepareStratumSIMDatasetNetworking changes only the owned simulator pod and
// its scoped transit. NICo remains the DHCP authority. Reconciliation reuses a
// matching native network and never reloads a live lease catalog.
func (c Client) PrepareStratumSIMDatasetNetworking(ctx context.Context, cert *ClientCertificate, req StratumSIMDatasetNetworkRequest) error {
	if cert == nil {
		return fmt.Errorf("dataset networking requires a Forge certificate")
	}
	// Validate the entire transform before any remote mutation. The actual PXE
	// address is resolved from the same-node Kubernetes endpoint below.
	if _, _, err := stratumSIMDatasetNetworkPayload(req, "127.0.0.1"); err != nil {
		return err
	}
	if cert.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("stratumsim prepare dataset native host networking", map[string]any{"namespace": req.Network.Namespace, "hosts": len(req.Model.Devices)})
	}
	if !c.remote {
		return fmt.Errorf("dataset networking requires the remote client")
	}
	if err := c.VerifyStratumSIMDataset(ctx, req.Network.Endpoint, *req.Manifest); err != nil {
		return err
	}
	observed, err := c.GetForgeNetworkSegments(ctx, cert)
	if err != nil {
		return err
	}
	var inventory map[string]json.RawMessage
	if err = json.Unmarshal(observed, &inventory); err != nil {
		return err
	}
	if _, err = stratumSIMNetworkExists(inventory["network_segments"], req.Network); err != nil {
		return err
	}
	// Resolve the explicit lab OOB domain before changing pod networking.
	if _, err = stratumSIMBMCNetworkDomain(inventory["network_segments"], req.Network.DomainBMCIPAddress); err != nil {
		return err
	}
	req.Network.DatasetSHA256 = req.Manifest.SHA256
	req.Network.DHCPProxyScript = stratumSIMDHCPProxyScript
	req.Network.HostMACs = nil
	for _, d := range req.Model.Devices {
		if d.Role == "host" {
			req.Network.HostMACs = append(req.Network.HostMACs, d.HostMAC)
		}
	}
	raw, _ := json.Marshal(req.Network)
	output, err := c.RemoteScriptCapture(c.WithRemoteKubeconfig("python3 -c "+nico.ShellQuote(stratumSIMNetworkScript)+" "+nico.ShellQuote(string(raw))), nil)
	if err != nil {
		return fmt.Errorf("prepare dataset native transit: %w", err)
	}
	var endpoints struct {
		DHCP string `json:"dhcp"`
		PXE  string `json:"pxe"`
	}
	if err = json.Unmarshal([]byte(strings.TrimSpace(output)), &endpoints); err != nil {
		return err
	}
	payload, marker, err := stratumSIMDatasetNetworkPayload(req, endpoints.PXE)
	if err != nil {
		return err
	}
	if err = c.ensureStratumSIMForgeNetwork(ctx, cert, req.Network); err != nil {
		return err
	}
	var current struct {
		Loaded     bool `json:"loaded"`
		Datacenter *struct {
			Description string `json:"description"`
		} `json:"datacenter"`
	}
	if err = stratumSIMNativeRead(ctx, req.Network.Endpoint, "/api/v1/deployments/current", &current); err != nil {
		return err
	}
	if current.Loaded {
		if current.Datacenter == nil || !strings.Contains(current.Datacenter.Description, "\n"+marker+"\n") {
			return fmt.Errorf("existing dataset native configuration differs; refusing to reset simulator state")
		}
		return c.VerifyStratumSIMDataset(ctx, req.Network.Endpoint, *req.Manifest)
	}
	derived := *req.Manifest
	derived.Payload = payload
	_, err = c.LoadStratumSIMDataset(ctx, req.Network.Endpoint, &derived)
	return err
}
