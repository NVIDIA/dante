// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package shim

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const routedLinkOwner = "nico-hardware-shim"
const metadataPeerPort = "pf0dpu1_if"

// removeRoutedLinks removes only VRFs created by this shim, when their VPC is
// no longer assigned.
func (d OVSDataplane) removeRoutedLinks(ctx context.Context, projection *Projection) error {
	output, err := d.Runner.Run(ctx, "ip", "-j", "link", "show", "type", "vrf")
	if err != nil {
		return err
	}
	var links []struct {
		Name  string `json:"ifname"`
		Owner string `json:"ifalias"`
	}
	if err := json.Unmarshal([]byte(output), &links); err != nil {
		return err
	}
	for _, link := range links {
		if link.Owner != routedLinkOwner || (projection != nil && link.Name == projection.VRF) {
			continue
		}
		if err := d.run(ctx, "systemctl", "stop", "vm-nico-metadata.service"); err != nil {
			return err
		}
		if err := d.run(ctx, "ip", "address", "flush", "dev", dhcpPort, "scope", "global"); err != nil {
			return err
		}
		if err := d.run(ctx, "ip", "link", "delete", link.Name); err != nil {
			return err
		}
		if err := d.run(ctx, "podman", "rm", "--force", "--ignore", "nico-evpn"); err != nil {
			return err
		}
	}
	if projection == nil || projection.VRF == "" {
		if err := d.clearNativeMetadata(ctx); err != nil {
			return err
		}
		return d.removeEVPNLinks(ctx)
	}
	return nil
}

func (d OVSDataplane) applyRouted(ctx context.Context, projection *Projection) error {
	// Keep the host-facing OVS port used by NICo's DHCP server. Linux owns
	// routing beyond that port; a routed VNI must not flood host packets into
	// the existing bridged-VNI tunnels.
	output, err := d.Runner.Run(ctx, "ip", "-j", "link", "show", "type", "vrf")
	if err != nil {
		return err
	}
	var links []struct {
		Name  string `json:"ifname"`
		Owner string `json:"ifalias"`
	}
	if err := json.Unmarshal([]byte(output), &links); err != nil {
		return err
	}
	present := false
	for _, link := range links {
		if link.Name == projection.VRF {
			if link.Owner != routedLinkOwner {
				return fmt.Errorf("VRF %s is not owned by the DPU shim", link.Name)
			}
			present = true
		}
	}
	// Offset the VNI to avoid the kernel's reserved routing table numbers.
	table := strconv.Itoa(10000000 + projection.VNI)
	if !present {
		if err := d.run(ctx, "ip", "link", "add", projection.VRF, "type", "vrf", "table", table); err != nil {
			return err
		}
	}
	commands := [][]string{
		{"ip", "link", "set", "dev", projection.VRF, "alias", routedLinkOwner},
		{"ip", "link", "set", "dev", projection.VRF, "up"},
		{"ip", "link", "set", "dev", dhcpPort, "master", projection.VRF},
		{"ip", "address", "flush", "dev", dhcpPort, "scope", "global"},
		{"ip", "route", "replace", "table", table, "unreachable", "default", "metric", "4278198272"},
		{"ip", "-6", "route", "replace", "table", table, "unreachable", "default", "metric", "4278198272"},
		{"sysctl", "-w", "net.ipv4.ip_forward=1"},
		{"sysctl", "-w", "net.ipv6.conf.all.forwarding=1"},
		{"sysctl", "-w", "net.ipv4.conf.all.rp_filter=0"},
		{"sysctl", "-w", "net.ipv4.conf.default.rp_filter=0"},
		{"sysctl", "-w", "net.ipv4.conf." + dhcpPort + ".rp_filter=0"},
	}
	for _, address := range projection.Addresses {
		commands = append(commands, []string{"ip", "address", "add", address, "dev", dhcpPort})
	}
	for _, port := range []string{hostPort, dhcpPort, bridgeName} {
		commands = append(commands, []string{"ip", "link", "set", "dev", port, "up"})
	}
	commands = append(commands,
		[]string{"ovs-ofctl", "del-flows", bridgeName},
		[]string{"ovs-ofctl", "add-flow", bridgeName, "priority=100,in_port=" + hostPort + ",actions=output:" + dhcpPort},
		[]string{"ovs-ofctl", "add-flow", bridgeName, "priority=100,in_port=" + dhcpPort + ",actions=output:" + hostPort},
		[]string{"ovs-ofctl", "add-flow", bridgeName, "priority=0,actions=drop"},
	)
	for _, command := range commands {
		if err := d.run(ctx, command...); err != nil {
			return err
		}
	}
	// A VM has no physical metadata subfunction. Expose the real agent's
	// loopback listener only to this host, when Nico requests an FMDS gateway.
	// Avoid adding a connected /32 route for EVPN redistribution.
	if projection.Metadata != nil {
		if err := d.applyNativeMetadata(ctx, projection.Metadata); err != nil {
			return err
		}
	} else if slices.Contains(projection.Addresses, "169.254.169.253/30") {
		if err := d.clearNativeMetadata(ctx); err != nil {
			return err
		}
		if err := d.run(ctx, "ip", "address", "add", "169.254.169.254/32", "dev", dhcpPort, "noprefixroute"); err != nil {
			return err
		}
		if err := d.run(ctx, "systemctl", "start", "vm-nico-metadata.service"); err != nil {
			return err
		}
	} else {
		if err := d.clearNativeMetadata(ctx); err != nil {
			return err
		}
		if err := d.run(ctx, "systemctl", "stop", "vm-nico-metadata.service"); err != nil {
			return err
		}
	}
	return d.applyEVPN(ctx, projection)
}

func (d OVSDataplane) applyNativeMetadata(ctx context.Context, metadata *MetadataProjection) error {
	// The image provides a connected veth pair. NICo owns pf0dpu1 and its
	// .254 endpoint/return routes; NVUE owns this peer and its tenant VRF.
	commands := [][]string{
		{"ip", "link", "set", "dev", metadataPeerPort, "master", metadata.VRF},
		{"ip", "address", "flush", "dev", metadataPeerPort, "scope", "global"},
	}
	for _, address := range metadata.Addresses {
		commands = append(commands, []string{"ip", "address", "add", address, "dev", metadataPeerPort})
	}
	commands = append(commands,
		[]string{"ip", "link", "set", "dev", metadataPeerPort, "up"},
		[]string{"sysctl", "-w", "net.ipv4.conf." + metadataPeerPort + ".rp_filter=0"},
		[]string{"systemctl", "start", "vm-nico-metadata.service"},
	)
	for _, command := range commands {
		if err := d.run(ctx, command...); err != nil {
			return err
		}
	}
	return nil
}

func (d OVSDataplane) clearNativeMetadata(ctx context.Context) error {
	output, err := d.Runner.Run(ctx, "ip", "-j", "link", "show")
	if err != nil {
		return err
	}
	var links []struct {
		Name  string `json:"ifname"`
		Owner string `json:"ifalias"`
	}
	if err := json.Unmarshal([]byte(output), &links); err != nil {
		return err
	}
	for _, link := range links {
		if link.Name != metadataPeerPort || link.Owner != routedLinkOwner {
			continue
		}
		// Preserve the physical-boundary pair and the agent-owned endpoint.
		// Remove only the tenant association and HBN-side addresses.
		for _, command := range [][]string{
			{"systemctl", "stop", "vm-nico-metadata.service"},
			{"ip", "address", "flush", "dev", metadataPeerPort, "scope", "global"},
			{"ip", "link", "set", "dev", metadataPeerPort, "nomaster"},
		} {
			if err := d.run(ctx, command...); err != nil {
				return err
			}
		}
	}
	return nil
}

// Release the kernel VXLAN socket before OVS restores the bridged admin path.
// Also handle retries after the tenant VRF has already been removed.
func (d OVSDataplane) removeEVPNLinks(ctx context.Context) error {
	output, err := d.Runner.Run(ctx, "ip", "-j", "link", "show")
	if err != nil {
		return err
	}
	var links []struct {
		Name string `json:"ifname"`
	}
	if err := json.Unmarshal([]byte(output), &links); err != nil {
		return err
	}
	for _, name := range []string{"nico-evpn-svi", "nico-evpn-vx", "nico-evpn-br"} {
		for _, link := range links {
			if link.Name == name {
				if err := d.run(ctx, "ip", "link", "delete", name); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// applyEVPN connects the Linux tenant VRF to the simulated fabric using the
// route targets and identity supplied by NICo, rather than per-VM commands.
func (d OVSDataplane) applyEVPN(ctx context.Context, p *Projection) error {
	if err := d.removeEVPNLinks(ctx); err != nil {
		return err
	}
	vni := strconv.Itoa(p.VNI)
	for _, command := range [][]string{
		{"ip", "link", "add", "nico-evpn-br", "type", "bridge", "vlan_filtering", "1", "vlan_default_pvid", "0"},
		{"ip", "link", "add", "nico-evpn-vx", "type", "vxlan", "local", d.Config.FabricIP.String(), "dstport", "4789", "external", "vnifilter", "nolearning"},
		{"ip", "link", "set", "nico-evpn-vx", "master", "nico-evpn-br"},
		{"bridge", "link", "set", "dev", "nico-evpn-vx", "vlan_tunnel", "on", "neigh_suppress", "on", "learning", "off"},
		{"bridge", "vlan", "add", "dev", "nico-evpn-br", "vid", "100", "self"},
		{"bridge", "vlan", "add", "dev", "nico-evpn-vx", "vid", "100"},
		{"bridge", "vni", "add", "dev", "nico-evpn-vx", "vni", vni},
		{"bridge", "vlan", "add", "dev", "nico-evpn-vx", "vid", "100", "tunnel_info", "id", vni},
		{"ip", "link", "add", "nico-evpn-svi", "link", "nico-evpn-br", "type", "vlan", "id", "100"},
		{"ip", "link", "set", "nico-evpn-svi", "master", p.VRF},
	} {
		if err := d.run(ctx, command...); err != nil {
			return err
		}
	}
	for _, link := range []string{"nico-evpn-br", "nico-evpn-vx", "nico-evpn-svi"} {
		ip := d.Config.FabricIP.As4()
		mac := fmt.Sprintf("02:ee:%02x:%02x:%02x:%02x", ip[0], ip[1], ip[2], ip[3])
		if err := d.run(ctx, "ip", "link", "set", link, "address", mac, "mtu", "1450", "addrgenmode", "none", "up"); err != nil {
			return err
		}
		if err := d.run(ctx, "sysctl", "-w", "net.ipv4.conf."+link+".rp_filter=0"); err != nil {
			return err
		}
	}
	var config strings.Builder
	fmt.Fprintf(&config, "frr defaults datacenter\nlog stdout informational\nservice integrated-vtysh-config\nvrf %s\n vni %d\nexit-vrf\nrouter bgp %d\n bgp router-id %s\n no bgp default ipv4-unicast\n", p.VRF, p.VNI, p.ASN, p.RouterID)
	for _, peer := range d.Config.FabricPeerIPs {
		fmt.Fprintf(&config, " neighbor %s remote-as external\n", peer)
	}
	config.WriteString(" address-family l2vpn evpn\n  advertise-all-vni\n")
	for _, peer := range d.Config.FabricPeerIPs {
		fmt.Fprintf(&config, "  neighbor %s activate\n", peer)
	}
	fmt.Fprintf(&config, " exit-address-family\nexit\nrouter bgp %d vrf %s\n bgp router-id %s\n", p.ASN, p.VRF, p.RouterID)
	// Like HBN, peer passively with only the hosts NICo configured, so host-announced routes
	// (e.g. MetalLB service VIPs) reach the fabric within NICo's policy.
	for _, peer := range p.HostPeers {
		fmt.Fprintf(&config, " neighbor %[1]s remote-as %[2]s\n neighbor %[1]s passive\n", peer.Address, peer.RemoteAS)
	}
	config.WriteString(" address-family ipv4 unicast\n  redistribute connected\n")
	for index, peer := range p.HostPeers {
		fmt.Fprintf(&config, "  neighbor %[1]s activate\n  neighbor %[1]s route-map HOST-IN-%[2]d in\n  neighbor %[1]s route-map HOST-OUT out\n  neighbor %[1]s maximum-prefix %[3]d\n", peer.Address, index, hostMaxPrefixes)
	}
	config.WriteString(" exit-address-family\n address-family l2vpn evpn\n  advertise ipv4 unicast\n")
	for _, target := range p.ImportRTs {
		fmt.Fprintf(&config, "  route-target import %s\n", target)
	}
	for _, target := range p.ExportRTs {
		fmt.Fprintf(&config, "  route-target export %s\n", target)
	}
	config.WriteString(" exit-address-family\nexit\n")
	config.WriteString(hostPolicy(p.HostPeers))
	image := d.Config.RouterImage
	if image == "" {
		image = defaultRouterImage
	}
	return d.run(ctx, "podman", "run", "--detach", "--replace", "--name", "nico-evpn", "--network", "host", "--privileged",
		image,
		"sh", "-ceu", `printf '%s' "$1" > /etc/frr/frr.conf; sed -i 's/^bgpd=no$/bgpd=yes/' /etc/frr/daemons; install -d -o frr -g frr /var/run/frr; exec /usr/lib/frr/watchfrr zebra mgmtd bgpd staticd`, "sh", config.String())
}
