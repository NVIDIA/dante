// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package shim

import (
	"bytes"
	"context"
	"encoding/json"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

// routedConfig is the NVUE subset NICo's FNN template renders for one host port; policy is
// spliced into router.policy and neighbor into the tenant VRF's BGP neighbors.
func routedConfig(t *testing.T, policy, neighbor string) map[string]any {
	t.Helper()
	text := `{
		"router":{"bgp":{"autonomous-system":4268099019,"router-id":"10.255.248.3"},"policy":{` + policy + `}},
		"interface":{"pf0hpf_if":{"ip":{"vrf":"vpc_61221","address":{"10.46.0.0/31":{},"169.254.169.253/30":{}}}}},
		"vrf":{"vpc_61221":{"evpn":{"vni":{"61221":{}}},"router":{"bgp":{
			"neighbor":{` + neighbor + `},
			"peer-group":{"tenant":{"remote-as":"external"},"numbered":{"remote-as":4200000001}}
		}}}}
	}`
	decoder := json.NewDecoder(bytes.NewReader([]byte(text)))
	decoder.UseNumber()
	var config map[string]any
	if err := decoder.Decode(&config); err != nil {
		t.Fatal(err)
	}
	return config
}

const nicoInstancePolicy = `
	"prefix-list":{
		"DPU_FROM_INSTANCE_PREFIX_LIST_vpc_61221_if_10":{"rule":{
			"65535":{"action":"deny","match":{"any":{}}},
			"1000":{"action":"permit","match":{"10.46.1.0/27":{"max-prefix-len":32}}}
		}},
		"DPU_FROM_INSTANCE_PREFIX_LIST_IPV6_vpc_61221_if_10":{"type":"ipv6","rule":{"65535":{"action":"deny","match":{"any":{}}}}}
	},
	"route-map":{"dpu_from_instance_vpc_61221_if_10":{"rule":{
		"9":{"action":{"permit":{}},"match":{"type":"ipv4","ip-prefix-list":"DPU_FROM_INSTANCE_PREFIX_LIST_vpc_61221_if_10","community-list":"BYOIP_LEAK_AND_DROP_EVPN_COMMUNITY_LIST"},"set":{"tag":65102}},
		"11":{"action":{"permit":{}},"match":{"type":"ipv4","ip-prefix-list":"DPU_FROM_INSTANCE_PREFIX_LIST_vpc_61221_if_10"},"set":{"tag":65101,"community":{"none":{}}}},
		"65535":{"action":{"deny":{}}}
	}}}`

const nicoHostNeighbor = `"10.46.0.1":{"passive-mode":"on","peer-group":"tenant","type":"numbered","address-family":{
	"ipv4-unicast":{"policy":{"inbound":{"route-map":"dpu_from_instance_vpc_61221_if_10"},"outbound":{"route-map":"dpu_to_instance"}}}}}`

func TestExtractHostPeersFollowsNicoPolicy(t *testing.T) {
	for name, test := range map[string]struct {
		policy, neighbor string
		want             []HostPeer
	}{
		"authorized prefixes only": {
			policy: nicoInstancePolicy,
			// The IPv6 and off-link neighbors are not host peers.
			neighbor: nicoHostNeighbor + `,"fd00::1":{"peer-group":"tenant"},"10.99.0.1":{"peer-group":"tenant"}`,
			want: []HostPeer{{Address: "10.46.0.1", RemoteAS: "external", Filters: [][]PrefixRule{{
				{Permit: true, Prefix: "10.46.1.0/27", MaxLength: 32}, {Prefix: "any"},
			}}}},
		},
		"no inbound policy denies all": {
			policy:   nicoInstancePolicy,
			neighbor: `"10.46.0.1":{"peer-group":"numbered"}`,
			want:     []HostPeer{{Address: "10.46.0.1", RemoteAS: "4200000001"}},
		},
		"unmodelled conditional deny denies all": {
			policy: strings.Replace(nicoInstancePolicy, `"65535":{"action":{"deny":{}}}`,
				`"5":{"action":{"deny":{}},"match":{"community-list":"X"}},"65535":{"action":{"deny":{}}}`, 1),
			neighbor: nicoHostNeighbor,
			want:     []HostPeer{{Address: "10.46.0.1", RemoteAS: "external"}},
		},
		"an earlier catch-all deny shadows later permits": {
			policy:   strings.Replace(nicoInstancePolicy, `"65535":{"action":{"deny":{}}}`, `"5":{"action":{"deny":{}}}`, 1),
			neighbor: nicoHostNeighbor,
			want:     []HostPeer{{Address: "10.46.0.1", RemoteAS: "external"}},
		},
		"no neighbor, no peer": {policy: nicoInstancePolicy},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ExtractDataplane(routedConfig(t, test.policy, test.neighbor))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.HostPeers, test.want) {
				t.Fatalf("HostPeers = %#v, want %#v", got.HostPeers, test.want)
			}
		})
	}
}

func TestExtractHostPeersRejectsInvalidPrefixLength(t *testing.T) {
	policy := strings.Replace(nicoInstancePolicy, `"max-prefix-len":32`, `"max-prefix-len":33`, 1)
	if _, err := ExtractDataplane(routedConfig(t, policy, nicoHostNeighbor)); err == nil {
		t.Fatal("accepted max-prefix-len 33")
	}
}

func TestApplyRoutedRendersHostPolicy(t *testing.T) {
	runner := &recordingRunner{}
	dataplane := OVSDataplane{Runner: runner, Config: Config{FabricIP: netip.MustParseAddr("10.120.0.25"), FabricPeerIPs: []netip.Addr{netip.MustParseAddr("10.120.0.1")}}}
	projection := &Projection{VNI: 61221, VRF: "vpc_61221", ASN: 4268099019, RouterID: "10.255.248.3", Addresses: []string{"10.46.0.0/31"},
		HostPeers: []HostPeer{
			{Address: "10.46.0.1", RemoteAS: "external", Filters: [][]PrefixRule{{{Permit: true, Prefix: "10.46.1.0/27", MaxLength: 32}, {Prefix: "any"}}}},
			{Address: "10.46.0.3", RemoteAS: "65100"},
		}}
	if err := dataplane.Apply(context.Background(), projection); err != nil {
		t.Fatal(err)
	}
	commands := strings.Join(runner.commands, "\n")
	for _, line := range []string{
		"router bgp 4268099019 vrf vpc_61221\n bgp router-id 10.255.248.3\n neighbor 10.46.0.1 remote-as external\n neighbor 10.46.0.1 passive\n",
		"  neighbor 10.46.0.1 activate\n  neighbor 10.46.0.1 route-map HOST-IN-0 in\n  neighbor 10.46.0.1 route-map HOST-OUT out\n  neighbor 10.46.0.1 maximum-prefix 256\n",
		"ip prefix-list HOST-IN-0-0 seq 5 permit 10.46.1.0/27 le 32\nip prefix-list HOST-IN-0-0 seq 10 deny any\n",
		"route-map HOST-IN-0 permit 10\n match ip address prefix-list HOST-IN-0-0\n set community none\n set large-community none\nexit\nroute-map HOST-IN-0 deny 65535\n",
		// A host without NICo policy is peered but every route it announces is denied.
		" neighbor 10.46.0.3 remote-as 65100\n",
		"route-map HOST-IN-1 deny 65535\nexit\nroute-map HOST-OUT deny 10\n",
	} {
		if !strings.Contains(commands, line) {
			t.Errorf("missing FRR config %q in:\n%s", line, commands)
		}
	}
	if strings.Contains(commands, "HOST-IN-1 permit") || strings.Contains(commands, "listen range") {
		t.Fatalf("host routes accepted beyond NICo's policy:\n%s", commands)
	}
}

func TestApplyRoutedWithoutHostPeersHasNoHostSession(t *testing.T) {
	runner := &recordingRunner{}
	dataplane := OVSDataplane{Runner: runner, Config: Config{FabricIP: netip.MustParseAddr("10.120.0.25")}}
	if err := dataplane.Apply(context.Background(), &Projection{VNI: 61221, VRF: "vpc_61221", ASN: 4268099019, RouterID: "10.255.248.3"}); err != nil {
		t.Fatal(err)
	}
	commands := strings.Join(runner.commands, "\n")
	if strings.Contains(commands, "passive") || strings.Contains(commands, "HOST-") {
		t.Fatalf("host BGP configured without a NICo host neighbor:\n%s", commands)
	}
}
