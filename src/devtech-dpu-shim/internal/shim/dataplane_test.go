// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package shim

import (
	"context"
	"encoding/json"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func TestExtractRoutedGateway(t *testing.T) {
	var config map[string]any
	if err := json.Unmarshal([]byte(`{
		"router":{"bgp":{"autonomous-system":4268060419,"router-id":"10.255.248.111"}},
		"interface":{"pf0hpf_if":{"ip":{
			"vrf":"vpc_60005",
			"address":{"169.254.169.253/30":{},"10.123.0.12/31":{}}
		}}},
		"vrf":{"vpc_60005":{"evpn":{"vni":{"60005":{}}}}}
	}`), &config); err != nil {
		t.Fatal(err)
	}
	got, err := ExtractDataplane(config)
	if err != nil {
		t.Fatal(err)
	}
	want := &Projection{VNI: 60005, VRF: "vpc_60005", ASN: 4268060419, RouterID: "10.255.248.111", Addresses: []string{"10.123.0.12/31", "169.254.169.253/30"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("projection = %#v, want %#v", got, want)
	}
}

type recordingRunner struct {
	commands []string
	vrfs     string
	links    string
}

func (r *recordingRunner) Run(_ context.Context, command string, args ...string) (string, error) {
	line := strings.Join(append([]string{command}, args...), " ")
	r.commands = append(r.commands, line)
	if line == "ip -j link show" {
		if r.links != "" {
			return r.links, nil
		}
		return "[]", nil
	}
	if line == "ip -j link show type vrf" {
		if r.vrfs != "" {
			return r.vrfs, nil
		}
		return "[]", nil
	}
	return "", nil
}

func TestReturnToAdminReleasesEVPNTunnel(t *testing.T) {
	for _, vrfs := range []string{`[]`, `[{"ifname":"vpc_60005","ifalias":"nico-hardware-shim"}]`} {
		runner := &recordingRunner{vrfs: vrfs, links: `[{"ifname":"nico-evpn-svi"},{"ifname":"nico-evpn-vx"},{"ifname":"nico-evpn-br"},{"ifname":"management"}]`}
		dataplane := OVSDataplane{Runner: runner, Config: Config{FabricIP: netip.MustParseAddr("10.120.0.25"), FabricPeerIPs: []netip.Addr{netip.MustParseAddr("10.120.0.1")}}}
		if err := dataplane.Apply(context.Background(), &Projection{VLAN: 2067, VNI: 1024548}); err != nil {
			t.Fatal(err)
		}
		commands := strings.Join(runner.commands, "\n")
		create := strings.Index(commands, "add-port br-vpc vxlan0")
		for _, name := range []string{"nico-evpn-svi", "nico-evpn-vx", "nico-evpn-br"} {
			remove := strings.Index(commands, "ip link delete "+name)
			if remove < 0 || create < remove {
				t.Fatalf("EVPN link %s must be removed before the OVS tunnel is created:\n%s", name, commands)
			}
		}
		if strings.Contains(commands, "delete management") {
			t.Fatal("modified an unrelated interface")
		}
	}
}

func TestApplyRoutedGatewayIsIsolated(t *testing.T) {
	runner := &recordingRunner{}
	dataplane := OVSDataplane{Runner: runner, Config: Config{FabricIP: netip.MustParseAddr("10.120.0.25"), FabricPeerIPs: []netip.Addr{netip.MustParseAddr("10.120.0.1")}}}
	projection := &Projection{VNI: 60005, VRF: "vpc_60005", ASN: 4268060419, RouterID: "10.255.248.111", ImportRTs: []string{"4266030000:50100"}, ExportRTs: []string{"4266030000:50200"}, Addresses: []string{"10.123.0.12/31", "169.254.169.253/30"}}
	if err := dataplane.Apply(context.Background(), projection); err != nil {
		t.Fatal(err)
	}
	commands := strings.Join(runner.commands, "\n")
	for _, command := range []string{
		"ip link add vpc_60005 type vrf table 10060005",
		"ip link set dev pf0hpf_if master vpc_60005",
		"ip address add 10.123.0.12/31 dev pf0hpf_if",
		"ip address add 169.254.169.253/30 dev pf0hpf_if",
		"ip address add 169.254.169.254/32 dev pf0hpf_if noprefixroute",
		"systemctl start vm-nico-metadata.service",
		"ip route replace table 10060005 unreachable default",
		"in_port=host0,actions=output:pf0hpf_if",
		"in_port=pf0hpf_if,actions=output:host0",
		"type vxlan local 10.120.0.25 dstport 4789 external vnifilter nolearning",
		"route-target import 4266030000:50100",
		"route-target export 4266030000:50200",
		"neighbor 10.120.0.1 remote-as external",
		"net.ipv4.conf.pf0hpf_if.rp_filter=0",
	} {
		if !strings.Contains(commands, command) {
			t.Errorf("missing command %q in:\n%s", command, commands)
		}
	}
	if strings.Contains(commands, "type=vxlan") || strings.Contains(commands, "MASQUERADE") {
		t.Fatalf("routed packets must not use bridged flooding or NAT:\n%s", commands)
	}
}

func TestClearRoutedGateway(t *testing.T) {
	runner := &recordingRunner{vrfs: `[{"ifname":"vpc_60005","ifalias":"nico-hardware-shim"},{"ifname":"management"}]`}
	if err := (OVSDataplane{Runner: runner}).Apply(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	commands := strings.Join(runner.commands, "\n")
	if !strings.Contains(commands, "systemctl stop vm-nico-metadata.service\nip address flush dev pf0hpf_if scope global\nip link delete vpc_60005") {
		t.Fatalf("old tenant addresses must be removed before deleting its VRF:\n%s", commands)
	}
	if strings.Contains(commands, "delete management") {
		t.Fatal("modified an unrelated VRF")
	}
}

func TestRoutedMetadataRequiresNicoGateway(t *testing.T) {
	runner := &recordingRunner{}
	dataplane := OVSDataplane{Runner: runner, Config: Config{FabricIP: netip.MustParseAddr("10.120.0.25")}}
	projection := &Projection{VNI: 60005, VRF: "vpc_60005", Addresses: []string{"10.123.0.12/31"}}
	if err := dataplane.Apply(context.Background(), projection); err != nil {
		t.Fatal(err)
	}
	commands := strings.Join(runner.commands, "\n")
	if strings.Contains(commands, "169.254.169.254") || strings.Contains(commands, "start vm-nico-metadata") {
		t.Fatalf("metadata was exposed without Nico requesting its gateway:\n%s", commands)
	}
	if !strings.Contains(commands, "systemctl stop vm-nico-metadata.service") {
		t.Fatal("metadata must stop when no longer requested")
	}
}
