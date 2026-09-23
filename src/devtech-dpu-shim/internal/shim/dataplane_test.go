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

func TestNativeMetadataUsesSeparateConnectedPeer(t *testing.T) {
	// This is the split emitted by NICo's DpuOs FNN startup template:
	// the tenant subnet stays on pf0hpf_if, FMDS gateway on pf0dpu1_if.
	var config map[string]any
	if err := json.Unmarshal([]byte(`{
		"router":{"bgp":{"autonomous-system":4268060419,"router-id":"10.255.248.111"}},
		"interface":{
			"pf0hpf_if":{"ip":{"vrf":"vpc_60005","address":{"10.123.0.12/31":{}}}},
			"pf0dpu1_if":{"ip":{"vrf":"vpc_60005","address":{"169.254.169.253/30":{}}}}
		},
		"vrf":{"vpc_60005":{"evpn":{"vni":{"60005":{}}}}}
	}`), &config); err != nil {
		t.Fatal(err)
	}
	projection, err := ExtractDataplane(config)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(projection.Addresses, []string{"10.123.0.12/31"}) {
		t.Fatalf("host addresses include the metadata gateway: %#v", projection.Addresses)
	}
	wantMetadata := &MetadataProjection{VRF: "vpc_60005", Addresses: []string{"169.254.169.253/30"}}
	if !reflect.DeepEqual(projection.Metadata, wantMetadata) {
		t.Fatalf("metadata = %#v, want %#v", projection.Metadata, wantMetadata)
	}
	runner := &recordingRunner{}
	dataplane := OVSDataplane{Runner: runner, Config: Config{
		FabricIP: netip.MustParseAddr("10.120.0.25"), FabricPeerIPs: []netip.Addr{netip.MustParseAddr("10.120.0.1")},
	}}
	if err := dataplane.Apply(context.Background(), projection); err != nil {
		t.Fatal(err)
	}
	commands := strings.Join(runner.commands, "\n")
	for _, command := range []string{
		"ip link set dev pf0dpu1_if master vpc_60005",
		"ip address add 169.254.169.253/30 dev pf0dpu1_if",
		"ip address add 10.123.0.12/31 dev pf0hpf_if",
		"systemctl start vm-nico-metadata.service",
		"podman run --detach --replace --name nico-evpn --network host --privileged",
	} {
		if !strings.Contains(commands, command) {
			t.Errorf("missing %q in:\n%s", command, commands)
		}
	}
	for _, forbidden := range []string{
		"169.254.169.253/30 dev pf0hpf_if", "169.254.169.254", "dev pf0dpu1 ", "MASQUERADE",
	} {
		if strings.Contains(commands, forbidden) {
			t.Errorf("native metadata changed the host or agent endpoint using %q:\n%s", forbidden, commands)
		}
	}
	objectValue(objectValue(objectValue(config["interface"])[metadataPeerPort])["ip"])["vrf"] = "vpc_60006"
	if _, err := ExtractDataplane(config); err == nil {
		t.Fatal("metadata must not cross into another tenant VRF")
	}
}

func TestReturnToAdminDetachesOnlyOwnedMetadataPeer(t *testing.T) {
	for _, vrfs := range []string{`[]`, `[{"ifname":"vpc_60005","ifalias":"nico-hardware-shim"}]`} {
		runner := &recordingRunner{
			vrfs:  vrfs,
			links: `[{"ifname":"pf0dpu1_if","ifalias":"nico-hardware-shim"},{"ifname":"pf0dpu1"}]`,
		}
		if err := (OVSDataplane{Runner: runner}).Apply(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		commands := strings.Join(runner.commands, "\n")
		for _, command := range []string{
			"systemctl stop vm-nico-metadata.service",
			"ip address flush dev pf0dpu1_if scope global",
			"ip link set dev pf0dpu1_if nomaster",
		} {
			if !strings.Contains(commands, command) {
				t.Errorf("missing metadata cleanup %q:\n%s", command, commands)
			}
		}
		if strings.Contains(commands, "delete pf0dpu1") || strings.Contains(commands, "dev pf0dpu1 ") {
			t.Fatalf("cleanup must preserve the connected pair and agent endpoint:\n%s", commands)
		}
	}
	runner := &recordingRunner{links: `[{"ifname":"pf0dpu1_if","ifalias":"other-owner"}]`}
	if err := (OVSDataplane{Runner: runner}).Apply(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(runner.commands, "\n"), "dev pf0dpu1_if") {
		t.Fatal("cleanup modified an unowned metadata interface")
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

// The EVPN FRR container must be started from the lab registry's tag (or an
// explicit override), never from a build digest: a digest only exists in the
// one registry that built it, so on every other station the pull fails with
// "manifest unknown", the shim answers NVUE apply with 500 and the host stays
// in WaitingForNetworkConfig forever (observed live on station-2-rtx).
func TestApplyRoutedRunsRouterImageByTag(t *testing.T) {
	projection := &Projection{VNI: 61229, VRF: "vpc_61229", ASN: 4266030000, RouterID: "10.255.247.3", Addresses: []string{"7.243.100.0/31", "169.254.169.253/30"}}
	for name, test := range map[string]struct {
		configured string
		want       string
	}{
		"default":  {want: " 192.168.49.1:5000/nico/nico-local-router:nico-local sh -ceu "},
		"override": {configured: "registry.example:5000/router:test", want: " registry.example:5000/router:test sh -ceu "},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &recordingRunner{}
			dataplane := OVSDataplane{Runner: runner, Config: Config{
				FabricIP: netip.MustParseAddr("10.120.0.23"), FabricPeerIPs: []netip.Addr{netip.MustParseAddr("10.120.0.1")},
				RouterImage: test.configured,
			}}
			if err := dataplane.Apply(context.Background(), projection); err != nil {
				t.Fatal(err)
			}
			commands := strings.Join(runner.commands, "\n")
			if !strings.Contains(commands, "podman run --detach --replace --name nico-evpn --network host --privileged"+test.want) {
				t.Fatalf("missing podman run with image %q in:\n%s", test.want, commands)
			}
			if strings.Contains(commands, "@sha256:") {
				t.Fatalf("router image must not be pinned by digest:\n%s", commands)
			}
		})
	}
}

func TestConfigRouterImageDefaultsToTagAndHonorsOverride(t *testing.T) {
	base := map[string]string{
		"NVUE_USERNAME": "carbide", "NVUE_PASSWORD": "secret",
		"DPU_FABRIC_ADDRESS": "10.120.0.23/24", "DPU_FABRIC_PEER_IPS": "10.120.0.1",
	}
	config, err := ConfigFromEnvironment(func(name string) string { return base[name] })
	if err != nil {
		t.Fatal(err)
	}
	if config.RouterImage != "192.168.49.1:5000/nico/nico-local-router:nico-local" {
		t.Fatalf("default RouterImage = %q", config.RouterImage)
	}
	base["NICO_ROUTER_IMAGE"] = "registry.example:5000/router:test"
	config, err = ConfigFromEnvironment(func(name string) string { return base[name] })
	if err != nil {
		t.Fatal(err)
	}
	if config.RouterImage != "registry.example:5000/router:test" {
		t.Fatalf("overridden RouterImage = %q", config.RouterImage)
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
