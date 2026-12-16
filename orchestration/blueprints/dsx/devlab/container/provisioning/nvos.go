// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"encoding/binary"
	"fmt"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"net"
	"net/netip"
	"strings"
)

// prepareNVOS declares the real switch OS identity and listeners before enrollment.
// The caller reserves the upper half of the BMC prefix for switch OS addresses.
func prepareNVOS(v map[string]any, interfaces, next []any, desired map[string]any, usedPorts map[int]bool, r factorytypes.InventoryRequest, prefix netip.Prefix, ordinal int) ([]any, error) {
	if r.NVOSUsername == "" || r.NVOSPassword == "" {
		return nil, fmt.Errorf("explicit switch factory username and password are required")
	}
	if !prefix.IsValid() || !prefix.Addr().Is4() || prefix.Bits() < 16 || prefix.Bits() > 28 || ordinal < 0 {
		return nil, fmt.Errorf("invalid NVOS address allocation")
	}
	size := uint32(1) << uint(32-prefix.Bits())
	if uint32(ordinal) >= size/2-1 {
		return nil, fmt.Errorf("NVOS address allocation exhausted")
	}
	base := prefix.Masked().Addr().As4()
	offset := size - 2 - uint32(ordinal)
	var ipBytes [4]byte
	binary.BigEndian.PutUint32(ipBytes[:], binary.BigEndian.Uint32(base[:])+offset)
	ip := netip.AddrFrom4(ipBytes)
	mac := syntheticMAC("nvos", str(v["label"]))
	count := 0
	for _, raw := range interfaces {
		i := obj(raw)
		if i["kind"] == "nvos" {
			mac = str(i["mac"])
			count++
		}
	}
	parsed, err := net.ParseMAC(mac)
	if err != nil || len(parsed) != 6 || count > 1 {
		return nil, fmt.Errorf("invalid or duplicate declared NVOS interface")
	}
	mac = strings.ToLower(parsed.String())
	for _, raw := range next {
		if strings.EqualFold(str(obj(raw)["mac"]), mac) {
			return nil, fmt.Errorf("NVOS MAC duplicates another equipment interface")
		}
	}
	next = append(next, map[string]any{"id": "nvos", "kind": "nvos", "network": "dante-factory-bmc", "mac": mac, "assignment": map[string]any{"type": "static", "address": ip.String(), "prefix": prefix.Bits()}})
	desired["nvosMacAddresses"] = []string{mac}
	version := "25.02.2553"
	platform := str(v["type"])
	if platform == "vera-rubin-nvl-switch-tray" {
		version = "25.03.0762"
	} else if platform != "gb200-nvl-switch-tray" {
		return nil, fmt.Errorf("unsupported switch NVOS hardware profile")
	}
	protocols := array(v["protocols"])
	var protocol map[string]any
	for _, raw := range protocols {
		pr := obj(raw)
		if strings.EqualFold(str(pr["type"]), "NVOS") {
			if protocol != nil {
				return nil, fmt.Errorf("multiple NVOS protocols on switch")
			}
			protocol = pr
		}
	}
	if protocol == nil {
		protocol = map[string]any{"type": "NVOS"}
		protocols = append(protocols, protocol)
	}
	for _, key := range []string{"nvue_port", "ssh_port", "nmxc_port"} {
		port := 25000
		for usedPorts[port] && port <= 65535 {
			port++
		}
		if port > 65535 {
			return nil, fmt.Errorf("no free NVOS listener port")
		}
		protocol[key] = port
		usedPorts[port] = true
	}
	protocol["address"] = "0.0.0.0"
	protocol["hostname"] = str(v["label"])
	protocol["serial_number"] = str(desired["switchSerialNumber"])
	protocol["management_mac"] = mac
	protocol["management_interface"] = "nvos"
	protocol["endpoint_mode"] = "port_map"
	protocol["profile_selection"] = map[string]any{"nvos_version": version, "hardware_platform": platform}
	protocol["nmxc"] = map[string]any{"enabled": true}
	v["protocols"] = protocols
	return next, nil
}

func fleetRoutes(p plan) map[string]any {
	routes, ssh, nmxc, identities := map[string]any{}, map[string]any{}, map[string]any{}, map[string]any{}
	host := p.Simulator.Name + "-fleet-runtime." + p.Simulator.Namespace + ".svc.cluster.local"
	endpoint := func(host string, port int) map[string]any { return map[string]any{"host": host, "port": port} }
	for _, d := range p.Devices {
		upstream := host
		if relay := p.ChassisRelays[d.IP]; relay != "" && p.EndpointPorts[d.Port] == 0 {
			upstream = relay
		}
		routes[d.IP] = endpoint(upstream, d.Port)
		identities[d.IP] = map[string]any{"kind": d.Kind, "serial": d.Serial, "mac": d.MAC}
		if p.ChassisRelays[d.IP] != "" && (isCompute(d.Kind) || d.Kind == "bluefield-dpu") {
			obj(identities[d.IP])["chassis_power"] = true
		}
		if d.Kind == "bluefield-dpu" {
			for _, parent := range p.Devices {
				if parent.Label == d.Parent && isCompute(parent.Kind) {
					identities[d.IP].(map[string]any)["host_pf_mac"] = parent.HostMAC
				}
			}
		}
		if d.NVOSIP != "" {
			routes[d.NVOSIP] = endpoint(upstream, d.NVUEPort)
			ssh[d.NVOSIP] = endpoint(upstream, d.SSHPort)
			nmxc[d.NVOSIP] = endpoint(upstream, d.NMXCPort)
		}
	}
	result := map[string]any{"routes": routes, "ssh_routes": ssh, "nmxc_routes": nmxc, "identities": identities}
	if len(p.LocalRedfish) > 0 {
		targets := make(map[string]string, len(p.LocalRedfish))
		for ip := range p.LocalRedfish {
			targets[ip] = p.ChassisRelays[ip]
		}
		result["local_redfish"] = targets
	}
	if len(p.EndpointPorts) > 0 {
		ingress := map[int]map[string]any{}
		for _, d := range p.Devices {
			for _, backend := range []int{d.Port, d.NVUEPort, d.SSHPort, d.NMXCPort} {
				if front := p.EndpointPorts[backend]; front != 0 {
					ingress[backend] = map[string]any{"address": p.ChassisRelays[d.IP], "published_port": front}
				}
			}
		}
		result["device_ingress"] = ingress
	}
	return result
}

func compatibilityProxyImage(r Request) string {
	if r.CompatibilityProxyImage != "" {
		return r.CompatibilityProxyImage
	}
	return r.GoScoutImage
}
func configuredFleetRoutes(r Request, p plan) map[string]any {
	routes := fleetRoutes(p)
	for _, d := range p.Devices {
		if directBMC(r, d) {
			delete(obj(routes["routes"]), d.IP)
			delete(obj(routes["identities"]), d.IP)
		}
		if directNVOS(r, d) {
			delete(obj(routes["routes"]), d.NVOSIP)
			delete(obj(routes["ssh_routes"]), d.NVOSIP)
			delete(obj(routes["nmxc_routes"]), d.NVOSIP)
		}
	}
	if r.DPUAgentImage != "" {
		for _, d := range p.Devices {
			if d.Kind == "bluefield-dpu" {
				identity := obj(obj(routes["identities"])[d.IP])
				identity["oob_mac"] = d.HostMAC
				if d.ProductName == "BlueField-3 SmartNIC Main Card" {
					identity["product_name"] = d.ProductName
				}
			}
		}
	}
	if r.NMXCHelloMinor != 0 {
		routes["nmxc_hello_minor"] = r.NMXCHelloMinor
	}
	return routes
}
