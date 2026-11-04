// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package shim

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Projection is the concrete OVS state derived from one NICo/NVUE revision.
type Projection struct {
	VLAN      int                 `json:"vlan,omitempty"`
	VNI       int                 `json:"vni"`
	VRF       string              `json:"vrf,omitempty"`
	Addresses []string            `json:"addresses,omitempty"`
	ASN       int                 `json:"asn,omitempty"`
	RouterID  string              `json:"router_id,omitempty"`
	ImportRTs []string            `json:"import_rts,omitempty"`
	ExportRTs []string            `json:"export_rts,omitempty"`
	Metadata  *MetadataProjection `json:"metadata,omitempty"`

	// HostPeers are the host BGP sessions NICo configured in the tenant VRF.
	HostPeers []HostPeer `json:"host_peers,omitempty"`
}

// MetadataProjection describes the HBN side of the real DPU-OS metadata
// subfunction. Its connected agent-side peer is managed by the NICo agent.
type MetadataProjection struct {
	VRF       string   `json:"vrf"`
	Addresses []string `json:"addresses"`
}

// Dataplane is the extension boundary for development implementations of HBN.
// The first implementation uses OVS; future EVPN/BGP behavior remains behind
// this product-owned interface.
type Dataplane interface {
	Apply(context.Context, *Projection) error
}

type OVSDataplane struct {
	Config Config
	Runner Runner
}

func (d OVSDataplane) Apply(ctx context.Context, projection *Projection) error {
	if err := d.removeRoutedLinks(ctx, projection); err != nil {
		return err
	}
	if projection == nil {
		return d.run(ctx, "ovs-vsctl", "--if-exists", "del-br", bridgeName)
	}
	localIP := d.Config.FabricIP.String()
	remoteIPs := make([]string, 0, len(d.Config.FabricPeerIPs))
	for _, peer := range d.Config.FabricPeerIPs {
		remoteIPs = append(remoteIPs, peer.String())
	}
	commands := [][]string{
		{"ovs-vsctl", "--may-exist", "add-br", bridgeName},
		{"ovs-vsctl", "set", "bridge", bridgeName, "fail_mode=secure", "stp_enable=false"},
		{"ovs-vsctl", "--may-exist", "add-port", bridgeName, hostPort},
		{"ovs-vsctl", "--may-exist", "add-port", bridgeName, dhcpPort, "--", "set", "interface", dhcpPort, "type=internal"},
	}
	for _, command := range commands {
		if err := d.run(ctx, command...); err != nil {
			return err
		}
	}
	ports, err := d.Runner.Run(ctx, "ovs-vsctl", "list-ports", bridgeName)
	if err != nil {
		return err
	}
	for _, port := range strings.Fields(ports) {
		if strings.HasPrefix(port, tunnelPortPrefix) {
			if err := d.run(ctx, "ovs-vsctl", "--if-exists", "del-port", bridgeName, port); err != nil {
				return err
			}
		}
	}
	if projection.VRF != "" {
		return d.applyRouted(ctx, projection)
	}
	tunnelPorts := make([]string, 0, len(remoteIPs))
	for index, peer := range remoteIPs {
		tunnelPort := tunnelPortPrefix
		if index > 0 {
			tunnelPort += "-" + strconv.Itoa(index)
		}
		tunnelPorts = append(tunnelPorts, tunnelPort)
		arguments := []string{"--may-exist", "add-port", bridgeName, tunnelPort, "--", "set", "interface", tunnelPort, "type=vxlan",
			"options:local_ip=" + localIP, "options:remote_ip=" + peer,
			"options:key=" + strconv.Itoa(projection.VNI),
			"external_ids:nico-vlan=" + strconv.Itoa(projection.VLAN)}
		if err := d.run(ctx, append([]string{"ovs-vsctl"}, arguments...)...); err != nil {
			return err
		}
	}
	for _, command := range [][]string{
		{"ip", "link", "set", "dev", hostPort, "up"},
		{"ip", "link", "set", "dev", dhcpPort, "up"},
		{"ip", "link", "set", "dev", bridgeName, "up"},
		{"ovs-ofctl", "del-flows", bridgeName},
	} {
		if err := d.run(ctx, command...); err != nil {
			return err
		}
	}
	hostActions := make([]string, 0, len(tunnelPorts))
	for _, tunnelPort := range tunnelPorts {
		hostActions = append(hostActions, "output:"+tunnelPort)
	}
	hostMatch := "priority=100,in_port=" + hostPort
	flows := []string{
		"priority=200,in_port=" + hostPort + ",udp,tp_src=68,tp_dst=67,actions=output:" + dhcpPort,
		"priority=200,in_port=" + dhcpPort + ",udp,tp_src=67,tp_dst=68,actions=output:" + hostPort,
		hostMatch + ",actions=" + strings.Join(hostActions, ","),
	}
	for _, tunnelPort := range tunnelPorts {
		tunnelActions := "output:" + hostPort
		flows = append(flows, "priority=100,in_port="+tunnelPort+",actions="+tunnelActions)
	}
	flows = append(flows, "priority=0,actions=drop")
	for _, flow := range flows {
		if err := d.run(ctx, "ovs-ofctl", "add-flow", bridgeName, flow); err != nil {
			return err
		}
	}
	return nil
}

func (d OVSDataplane) run(ctx context.Context, command ...string) error {
	_, err := d.Runner.Run(ctx, command[0], command[1:]...)
	return err
}

// ExtractDataplane translates the NVUE subset emitted by the real DPU agent.
func ExtractDataplane(config map[string]any) (*Projection, error) {
	interfaces := objectValue(config["interface"])
	var accessVLAN *int
	for _, name := range []string{"pf0hpf_if", "pf0vf0_if"} {
		access := nestedValue(objectValue(interfaces[name]), "bridge", "domain", "br_default", "access")
		if access == nil {
			continue
		}
		value, err := integerValue(access)
		if err != nil {
			return nil, fmt.Errorf("host access VLAN is invalid: %w", err)
		}
		accessVLAN = &value
		break
	}
	if accessVLAN == nil {
		return extractRoutedDataplane(config, interfaces)
	}
	bridge := nestedObject(config, "bridge", "domain", "br_default")
	vlans := objectValue(bridge["vlan"])
	vnis := objectValue(objectValue(vlans[strconv.Itoa(*accessVLAN)])["vni"])
	if len(vnis) != 1 {
		return nil, fmt.Errorf("host access VLAN must map to exactly one VNI")
	}
	for vniText := range vnis {
		vni, err := strconv.Atoi(vniText)
		if err != nil {
			return nil, fmt.Errorf("NVUE VNI %q is not numeric", vniText)
		}
		return &Projection{VLAN: *accessVLAN, VNI: vni}, nil
	}
	return nil, nil
}

func extractRoutedDataplane(config map[string]any, interfaces map[string]any) (*Projection, error) {
	var hostInterface map[string]any
	for _, name := range []string{"pf0hpf_if", "pf0vf0_if"} {
		hostInterface = objectValue(interfaces[name])
		if hostInterface != nil {
			break
		}
	}
	vrfName, _ := nestedValue(hostInterface, "ip", "vrf").(string)
	if !strings.HasPrefix(vrfName, "vpc_") {
		return nil, nil
	}
	vnis := objectValue(nestedValue(objectValue(config["vrf"]), vrfName, "evpn", "vni"))
	if len(vnis) != 1 {
		return nil, fmt.Errorf("host routed VRF must map to exactly one EVPN VNI")
	}
	for vniText := range vnis {
		vni, err := strconv.Atoi(vniText)
		if err != nil {
			return nil, fmt.Errorf("NVUE VNI %q is not numeric", vniText)
		}
		if vni < 1 || vni > 16777215 {
			return nil, fmt.Errorf("NVUE VNI must be between 1 and 16777215")
		}
		if len(vrfName) > 15 {
			return nil, fmt.Errorf("host routed VRF exceeds the Linux interface name limit")
		}
		projection := &Projection{VNI: vni, VRF: vrfName}
		projection.ASN, err = integerValue(nestedValue(config, "router", "bgp", "autonomous-system"))
		if err != nil || projection.ASN < 1 || uint64(projection.ASN) > 4294967295 {
			return nil, fmt.Errorf("routed NVUE configuration requires a valid BGP ASN")
		}
		projection.RouterID, _ = nestedValue(config, "router", "bgp", "router-id").(string)
		if address, err := netip.ParseAddr(projection.RouterID); err != nil || !address.Is4() {
			return nil, fmt.Errorf("routed NVUE configuration requires an IPv4 BGP router ID")
		}
		bgp := nestedObject(config, "vrf", vrfName, "router", "bgp")
		for _, direction := range []struct {
			path        []string
			destination *[]string
		}{
			{[]string{"route-import", "from-evpn", "route-target"}, &projection.ImportRTs},
			{[]string{"route-export", "to-evpn", "route-target"}, &projection.ExportRTs},
		} {
			for target := range nestedObject(bgp, direction.path...) {
				if target == "auto" {
					continue
				}
				asn, number, ok := strings.Cut(target, ":")
				if !ok {
					return nil, fmt.Errorf("invalid EVPN route target %q", target)
				}
				if _, err := strconv.ParseUint(asn, 10, 32); err != nil {
					return nil, fmt.Errorf("invalid EVPN route target %q", target)
				}
				if _, err := strconv.ParseUint(number, 10, 32); err != nil {
					return nil, fmt.Errorf("invalid EVPN route target %q", target)
				}
				*direction.destination = append(*direction.destination, target)
			}
			slices.Sort(*direction.destination)
		}
		for address := range nestedObject(hostInterface, "ip", "address") {
			prefix, err := netip.ParsePrefix(address)
			if err != nil {
				return nil, fmt.Errorf("host routed address %q is invalid: %w", address, err)
			}
			projection.Addresses = append(projection.Addresses, prefix.String())
		}
		slices.Sort(projection.Addresses)
		if metadataInterface := objectValue(interfaces[metadataPeerPort]); metadataInterface != nil {
			metadataVRF, _ := nestedValue(metadataInterface, "ip", "vrf").(string)
			if metadataVRF != vrfName {
				return nil, fmt.Errorf("metadata subfunction must belong to host VRF %s", vrfName)
			}
			metadata := &MetadataProjection{VRF: metadataVRF}
			for address := range nestedObject(metadataInterface, "ip", "address") {
				prefix, err := netip.ParsePrefix(address)
				if err != nil {
					return nil, fmt.Errorf("metadata subfunction address %q is invalid: %w", address, err)
				}
				metadata.Addresses = append(metadata.Addresses, prefix.String())
			}
			if !slices.Contains(metadata.Addresses, "169.254.169.253/30") {
				return nil, fmt.Errorf("metadata subfunction requires the NICo gateway 169.254.169.253/30")
			}
			slices.Sort(metadata.Addresses)
			projection.Metadata = metadata
		}
		if projection.HostPeers, err = extractHostPeers(config, bgp, projection.Addresses); err != nil {
			return nil, err
		}
		return projection, nil
	}
	return nil, nil
}

func nestedObject(root map[string]any, path ...string) map[string]any {
	return objectValue(nestedValue(root, path...))
}

func nestedValue(root map[string]any, path ...string) any {
	var current any = root
	for _, element := range path {
		object := objectValue(current)
		if object == nil {
			return nil
		}
		current = object[element]
	}
	return current
}

func objectValue(value any) map[string]any {
	object, _ := value.(map[string]any)
	return object
}

func integerValue(value any) (int, error) {
	switch typed := value.(type) {
	case json.Number:
		result, err := strconv.Atoi(typed.String())
		if err != nil {
			return 0, err
		}
		return result, nil
	case float64:
		result := int(typed)
		if float64(result) != typed {
			return 0, fmt.Errorf("%v is not an integer", typed)
		}
		return result, nil
	case string:
		return strconv.Atoi(typed)
	default:
		return 0, fmt.Errorf("%v is not numeric", value)
	}
}
