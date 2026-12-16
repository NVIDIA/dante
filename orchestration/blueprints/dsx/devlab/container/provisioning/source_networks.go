// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"net/netip"
	"strings"
)

func sourceNetworkDefaults(r Request) Request {
	if r.AdminNetwork == "" {
		r.AdminNetwork = "10.224.0.0/20"
	}
	if r.DPUOSNetwork == "" {
		r.DPUOSNetwork = "198.20.0.0/20"
	}
	return r
}
func sourcePrefix(kind string, paired bool, host, admin, dpu string) string {
	if kind == "bluefield-dpu" {
		return dpu
	}
	if paired {
		return admin
	}
	return host
}
func sourceSegment(d device, devices []device) string {
	if d.Kind == "bluefield-dpu" {
		return "UNDERLAY"
	}
	for _, child := range devices {
		if child.Parent == d.Label {
			return "ADMIN"
		}
	}
	return "HOST_INBAND"
}
func networkPrefixesDisjoint(cidrs ...string) bool {
	prefixes := []netip.Prefix{}
	for _, cidr := range cidrs {
		p, e := netip.ParsePrefix(cidr)
		if e != nil || !p.Addr().Is4() || p != p.Masked() || p.Bits() < 16 || p.Bits() > 28 {
			return false
		}
		for _, prior := range prefixes {
			if p.Overlaps(prior) {
				return false
			}
		}
		prefixes = append(prefixes, p)
	}
	return true
}

func fleetLocalRoutes(r Request, p plan, core bool) string {
	addresses := []string{r.BMCNetwork}
	if core {
		addresses = append(addresses, r.HostNetwork, r.AdminNetwork, r.DPUOSNetwork)
	}
	if r.SharedSiteAgentNamespace != "" {
		addresses = nil
		for _, d := range p.Devices {
			if directBMC(r, d) {
				continue
			}
			addresses = append(addresses, d.IP, d.NVOSIP)
			if core {
				addresses = append(addresses, d.HostIP)
			}
		}
	}
	var routes []string
	for _, address := range addresses {
		if address != "" {
			routes = append(routes, "ip route replace local "+address+" dev lo")
		}
	}
	return strings.Join(routes, "\n")
}
