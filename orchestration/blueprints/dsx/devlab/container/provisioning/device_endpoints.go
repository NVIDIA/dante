// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
)

// The Incus endpoints need a stable target even when the Devlab pod is replaced.
// The public Services deliver to separate TCP listeners that enter through Incus.
func (c Client) configureEndpoints(ctx context.Context, r Request, p *plan, pairs []types.Chassis, rack []types.RackDevice) error {
	initialize := r.InitializeHardware != nil && *r.InitializeHardware
	fromEquipment := r.InitializeFromEquipment != nil && *r.InitializeFromEquipment
	for role, provider := range r.RedfishProviders {
		chassisRole := role == "host-bmc" || role == "dpu-bmc"
		if (!chassisRole && role != "power-shelf" && role != "nvlink-switch-tray") || (provider != "stratum" && provider != "rust" && !(provider == "local" && chassisRole)) {
			return fmt.Errorf("invalid Redfish provider %q for %q", provider, role)
		}
		if provider != "stratum" {
			initialize = true
		}
		if provider != "stratum" && r.EndpointImages[role] == "" {
			return fmt.Errorf("local Redfish for %s requires an endpoint image", role)
		}
	}
	if !initialize && !fromEquipment && len(r.EndpointImages) == 0 {
		return nil
	}
	if r.SharedSiteAgentNamespace == "" || r.DevlabImage == "" {
		return fmt.Errorf("Incus endpoints require a shared Devlab proxy")
	}
	if initialize || fromEquipment {
		hardware, err := c.chassisHardware(ctx, r, p.Simulator.APIURL, p.Simulator.DatasetSHA256, fromEquipment)
		if err != nil {
			return fmt.Errorf("read rack hardware before Incus initialization: %w", err)
		}
		if err := bindChassisHardware(hardware, pairs, rack); err != nil {
			return err
		}
		if r.RedfishProviders["nvlink-switch-tray"] == "rust" {
			for i := range rack {
				d := &rack[i]
				if d.Role != "nvlink-switch-tray" {
					continue
				}
				for _, protocol := range d.BMC.Hardware.Protocols {
					if strings.EqualFold(protocol.Type, "NVOS") && protocol.ProfileSelection != nil && protocol.ProfileSelection.Platform == "gb200-nvl-switch-tray" {
						d.NVOSVersion = protocol.ProfileSelection.Version
					}
				}
				if d.NVOSVersion == "" || d.BMC.Hardware.Type != "gb200-nvl-switch-tray" {
					return fmt.Errorf("missing compatible NVOS profile for %s", d.Name)
				}
			}
		}
		if c.StartHostScouts != nil && r.RedfishProviders["dpu-bmc"] == "rust" {
			network, err := c.provisioningNetwork(ctx, sourceNetworkDefaults(r))
			if err != nil {
				return err
			}
			for i := range pairs {
				pairs[i].Provisioning = network
			}
		}
	}
	selected := map[string][]*types.BMC{}
	for i := range pairs {
		selected["host-bmc"] = append(selected["host-bmc"], &pairs[i].Host)
		selected["dpu-bmc"] = append(selected["dpu-bmc"], &pairs[i].DPU)
	}
	trayPorts := map[int][]int{}
	for i := range rack {
		d := &rack[i]
		selected[d.Role] = append(selected[d.Role], &d.BMC)
		trayPorts[d.BMC.Port] = d.NVOSPorts
	}
	p.LocalRedfish = map[string]bool{}
	var ports []int
	for role, image := range r.EndpointImages {
		digest, err := hex.DecodeString(image)
		if err != nil || len(digest) != 32 || hex.EncodeToString(digest) != image || len(selected[role]) == 0 {
			return fmt.Errorf("invalid Incus image fingerprint or absent rack role %q", role)
		}
		for _, b := range selected[role] {
			b.Image = image
			if r.RedfishProviders[role] == "rust" {
				if role == "power-shelf" && (b.Hardware == nil || b.Hardware.Type != "gb200-power-shelf-33kw") {
					return fmt.Errorf("the native Lite-On BMC requires a GB200 33 kW power shelf")
				}
				b.RustRedfish = true
				continue
			}
			if r.RedfishProviders[role] == "local" {
				b.LocalRedfish = true
				p.LocalRedfish[b.Address] = true
				continue
			}
			ports = append(ports, b.Port)
			ports = append(ports, trayPorts[b.Port]...)
		}
	}
	if len(ports) == 0 {
		return nil
	}
	slices.Sort(ports)
	// Reserve all current simulator ports including roles still using legacy routes.
	used := map[int]bool{8088: true, 8089: true, 8092: true, 8093: true, 8094: true, 1079: true, 9370: true}
	for _, d := range p.Devices {
		for _, n := range []int{d.Port, d.NVUEPort, d.SSHPort, d.NMXCPort} {
			used[n] = true
		}
	}
	p.EndpointPorts = make(map[int]int, len(ports))
	var servicePorts []map[string]any
	next := 65535
	for _, n := range ports {
		for used[next] {
			next--
		}
		if next < 1024 || n < 1024 || n > 65535 || p.EndpointPorts[n] != 0 {
			return fmt.Errorf("invalid or duplicate mapped device port %d", n)
		}
		p.EndpointPorts[n] = next
		next--
		servicePorts = append(servicePorts, map[string]any{"name": fmt.Sprintf("tcp-%d", n), "port": n, "targetPort": n, "protocol": "TCP"})
	}
	name := r.Name + "-device-backend"
	m := meta(r, name, r.Namespace)
	m["annotations"] = map[string]any{"dante.nvidia.com/site-id": r.SiteID, fingerprintKey: p.Fingerprint}
	svc := map[string]any{"apiVersion": "v1", "kind": "Service", "metadata": m, "spec": map[string]any{"type": "ClusterIP", "ports": servicePorts, "selector": map[string]any{ownerKey: r.Name, sharedProxyLabel: r.Name}}}
	prior, err := c.Kube.Get(ctx, r.Namespace, "service", name)
	if err != nil {
		return err
	}
	if prior != nil {
		annotations := obj(obj(prior["metadata"])["annotations"])
		if err := own(prior, r); err != nil {
			return err
		}
		if annotations[fingerprintKey] != p.Fingerprint || annotations["dante.nvidia.com/site-id"] != r.SiteID {
			return fmt.Errorf("Devlab backend belongs to another site or inventory")
		}
	}
	if err := c.Kube.Apply(ctx, svc); err != nil {
		return err
	}
	live, err := c.Kube.Get(ctx, r.Namespace, "service", name)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(str(obj(live["spec"])["clusterIP"]))
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() {
		return fmt.Errorf("Devlab device backend requires a routable IPv4 ClusterIP")
	}
	for role := range r.EndpointImages {
		for _, b := range selected[role] {
			b.BackendIP = ip.String()
		}
	}
	return nil
}

func (c Client) chassisHardware(ctx context.Context, r Request, endpoint, digest string, fromEquipment bool) (*api.HardwareSnapshot, error) {
	if fromEquipment {
		return api.ReadEquipmentHardware(r.Workspace, r.DatasetFile, digest)
	}
	client, err := api.NewClient(endpoint, c.HTTP, api.Options{})
	if err != nil {
		return nil, err
	}
	return client.ReadHardware(ctx, digest)
}

func (c Client) provisioningNetwork(ctx context.Context, r Request) (*types.ProvisioningNetwork, error) {
	segments, err := c.siteSegments(ctx)
	if err != nil {
		return nil, err
	}
	_, gateway, err := siteAdminBinding(segments, r.AdminNetwork)
	if err != nil {
		return nil, err
	}
	relay, err := dpuRelayPrefix(r.DPUOSNetwork)
	if err != nil {
		return nil, err
	}
	network := &types.ProvisioningNetwork{AdminGateway: gateway, Underlay: relay.String()}
	for _, svc := range []struct {
		name, app string
		ip        *string
	}{
		{"nico-pxe-external-80", "nico-pxe", &network.PXE},
		{"nico-api-external", "nico-api", &network.API},
		{"nico-dhcp-external", "nico-dhcp", &network.DHCP},
	} {
		service, err := c.Kube.Get(ctx, r.Namespace, "service", svc.name)
		if err != nil {
			return nil, err
		}
		ingress := array(obj(obj(service["status"])["loadBalancer"])["ingress"])
		if len(ingress) != 1 || obj(obj(service["spec"])["selector"])["app.kubernetes.io/name"] != svc.app {
			return nil, fmt.Errorf("expected assigned load balancer for %s/%s", r.Namespace, svc.name)
		}
		ip, err := netip.ParseAddr(str(obj(ingress[0])["ip"]))
		if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() {
			return nil, fmt.Errorf("invalid service IPv4 for %s", svc.name)
		}
		*svc.ip = ip.String()
	}
	return network, nil
}

// Bind live devices by the modeled PCIe attachment and boot interface. An
// inventory mismatch must be discovered before Incus creates any instance.
func bindChassisHardware(snapshot *api.HardwareSnapshot, pairs []types.Chassis, rack []types.RackDevice) error {
	byLabel := make(map[string]*api.HardwareDevice, len(snapshot.Equipment))
	for i := range snapshot.Equipment {
		d := &snapshot.Equipment[i]
		if d.Enabled != nil && *d.Enabled {
			byLabel[d.Label] = d
		}
	}
	bound := map[string]bool{}
	for i := range pairs {
		pair := &pairs[i]
		host := byLabel[pair.Name]
		if host == nil || !isCompute(host.Type) {
			return fmt.Errorf("missing active compute tray %s", pair.Name)
		}
		var dpu *api.HardwareDevice
		for _, port := range host.Attachments {
			if port.Kind != "pcie_card" {
				continue
			}
			device := byLabel[port.Equipment]
			if device == nil || device.Type != "bluefield-dpu" {
				continue
			}
			if device.Label != pair.DPUEquipment {
				continue
			}
			pair.Slot = port.Slot
			if dpu != nil || bound[device.Label] || host.Container != device.Container {
				return fmt.Errorf("ambiguous live DPU attachment for %s", host.Label)
			}
			dpu = device
		}
		if dpu == nil {
			return fmt.Errorf("missing live BlueField attachment for %s", host.Label)
		}
		bound[dpu.Label] = true
		for target, model := range map[*types.BMC]*api.HardwareDevice{&pair.Host: host, &pair.DPU: dpu} {
			matching := false
			for _, id := range model.Identity {
				if id.Kind == "system" && id.Serial == target.Serial {
					matching = true
				}
			}
			if !matching {
				return fmt.Errorf("live hardware serial differs for %s", model.Label)
			}
			target.Hardware = model
		}
		if len(host.Boot) != 1 {
			return fmt.Errorf("expected one host boot interface for %s", host.Label)
		}
		boot := host.Boot[0].Interface
		pair.Secondary = boot.Equipment != dpu.Label
		interfaceID := boot.ID
		if pair.Secondary {
			interfaceID = "host-pf"
		}
		matches := 0
		for _, nic := range dpu.Interfaces {
			if nic.ID == interfaceID && nic.MAC != "" && (pair.Secondary || nic.MAC == pair.HostPFMAC) {
				pair.HostPFMAC = nic.MAC
				matches++
			}
		}
		if matches != 1 {
			return fmt.Errorf("host PF differs from live attachment for %s", dpu.Label)
		}
	}
	for _, pair := range pairs {
		host := pair.Host.Hardware
		if !bound[host.Boot[0].Interface.Equipment] {
			return fmt.Errorf("missing boot DPU for %s", host.Label)
		}
		for _, slot := range host.Attachments {
			if d := byLabel[slot.Equipment]; slot.Kind == "pcie_card" && d != nil && d.Type == "bluefield-dpu" && !bound[d.Label] {
				return fmt.Errorf("missing selected DPU %s on %s", d.Label, host.Label)
			}
		}
	}
	for i := range rack {
		model := byLabel[rack[i].Name]
		if model == nil || model.Container != rack[i].Rack {
			return fmt.Errorf("missing live rack device %s", rack[i].Name)
		}
		rack[i].BMC.Hardware = model
	}
	return nil
}
