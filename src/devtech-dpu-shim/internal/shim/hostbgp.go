// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package shim

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// hostMaxPrefixes caps what one host may announce; NICo's HBN config sets no count.
const hostMaxPrefixes = 256

// errUnsupportedPolicy marks inbound policy the shim cannot model; that host is denied everything.
var errUnsupportedPolicy = errors.New("unsupported host BGP policy")

// HostPeer is a host BGP session NICo configured in the tenant VRF.
type HostPeer struct {
	Address  string `json:"address"`
	RemoteAS string `json:"remote_as"`
	// Filters are NICo's inbound IPv4 prefix lists; a route any of them permits is accepted.
	Filters [][]PrefixRule `json:"filters,omitempty"`
}

// PrefixRule is one ordered prefix-list entry. Prefix "any" matches every IPv4 route; a
// non-zero MaxLength also matches more-specific routes up to that length.
type PrefixRule struct {
	Permit    bool   `json:"permit,omitempty"`
	Prefix    string `json:"prefix"`
	MaxLength int    `json:"max_length,omitempty"`
}

// extractHostPeers reads the host neighbors NICo configured in the tenant VRF and the
// prefix lists behind their inbound route-maps (HBN's dpu_from_instance_* policy).
func extractHostPeers(config, bgp map[string]any, hostAddresses []string) ([]HostPeer, error) {
	var peers []HostPeer
	for key, value := range nestedObject(bgp, "neighbor") {
		// Only IPv4 neighbors on the host link are host peers.
		address, err := netip.ParseAddr(key)
		if err != nil || !address.Is4() || !onHostLink(address, hostAddresses) {
			continue
		}
		neighbor := objectValue(value)
		peer := HostPeer{Address: address.String()}
		if peer.RemoteAS, err = hostRemoteAS(bgp, neighbor); err != nil {
			return nil, err
		}
		routeMap, _ := nestedValue(neighbor, "address-family", "ipv4-unicast", "policy", "inbound", "route-map").(string)
		peer.Filters, err = inboundFilters(nestedObject(config, "router", "policy"), routeMap)
		if errors.Is(err, errUnsupportedPolicy) {
			peer.Filters = nil
		} else if err != nil {
			return nil, fmt.Errorf("tenant BGP neighbor %s: %w", key, err)
		}
		peers = append(peers, peer)
	}
	slices.SortFunc(peers, func(a, b HostPeer) int { return strings.Compare(a.Address, b.Address) })
	return peers, nil
}

func onHostLink(address netip.Addr, hostAddresses []string) bool {
	for _, text := range hostAddresses {
		prefix, err := netip.ParsePrefix(text)
		if err == nil && !prefix.Addr().IsLinkLocalUnicast() && prefix.Contains(address) && prefix.Addr() != address {
			return true
		}
	}
	return false
}

// hostRemoteAS returns the neighbor's remote-as, else its peer group's, else external.
func hostRemoteAS(bgp, neighbor map[string]any) (string, error) {
	value := neighbor["remote-as"]
	if value == nil {
		group, _ := neighbor["peer-group"].(string)
		value = nestedValue(bgp, "peer-group", group, "remote-as")
	}
	if value == nil || value == "external" {
		return "external", nil
	}
	asn, err := integerValue(value)
	if err != nil || asn < 1 || uint64(asn) > 4294967295 {
		return "", fmt.Errorf("tenant BGP remote-as %v is invalid", value)
	}
	return strconv.Itoa(asn), nil
}

// inboundFilters resolves a route-map to the IPv4 prefix lists its permit rules match.
// Permits with other conditions only narrow, so they are dropped; conditional denies are unsupported.
func inboundFilters(policy map[string]any, routeMap string) ([][]PrefixRule, error) {
	ordered, err := orderedRules(nestedObject(policy, "route-map", routeMap, "rule"))
	if err != nil {
		return nil, fmt.Errorf("route-map %s: %w", routeMap, err)
	}
	var names []string
	for _, rule := range ordered {
		match := nestedObject(rule, "match")
		if nestedValue(rule, "action", "deny") != nil {
			if len(match) > 0 {
				return nil, errUnsupportedPolicy
			}
			break // later rules are unreachable
		}
		name, _ := match["ip-prefix-list"].(string)
		conditions := len(match)
		if kind, ok := match["type"]; ok {
			if kind != "ipv4" {
				continue
			}
			conditions--
		}
		if nestedValue(rule, "action", "permit") == nil || name == "" || conditions != 1 {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	var filters [][]PrefixRule
	for _, name := range slices.Compact(names) {
		rules, err := prefixListRules(nestedObject(policy, "prefix-list", name))
		if err != nil {
			return nil, fmt.Errorf("prefix list %s: %w", name, err)
		}
		if len(rules) > 0 {
			filters = append(filters, rules)
		}
	}
	return filters, nil
}

// prefixListRules flattens an IPv4 prefix list in rule order.
func prefixListRules(list map[string]any) ([]PrefixRule, error) {
	if kind, ok := list["type"]; ok && kind != "ipv4" {
		return nil, nil
	}
	ordered, err := orderedRules(nestedObject(list, "rule"))
	if err != nil {
		return nil, err
	}
	var rules []PrefixRule
	for _, rule := range ordered {
		action, _ := rule["action"].(string)
		if action != "permit" && action != "deny" {
			return nil, fmt.Errorf("rule action %q is invalid", action)
		}
		var entries []PrefixRule
		for text, attributes := range nestedObject(rule, "match") {
			entry, err := prefixRule(text, objectValue(attributes))
			if err != nil {
				return nil, err
			}
			entry.Permit = action == "permit"
			entries = append(entries, entry)
		}
		slices.SortFunc(entries, func(a, b PrefixRule) int { return strings.Compare(a.Prefix, b.Prefix) })
		rules = append(rules, entries...)
	}
	return rules, nil
}

// orderedRules returns NVUE policy rules by rule number, the order FRR evaluates them in.
func orderedRules(rules map[string]any) ([]map[string]any, error) {
	numbers := make(map[string]int, len(rules))
	for key := range rules {
		number, err := strconv.Atoi(key)
		if err != nil {
			return nil, fmt.Errorf("rule %q is not numeric", key)
		}
		numbers[key] = number
	}
	keys := slices.SortedFunc(maps.Keys(rules), func(a, b string) int { return cmp.Compare(numbers[a], numbers[b]) })
	ordered := make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		ordered = append(ordered, objectValue(rules[key]))
	}
	return ordered, nil
}

func prefixRule(text string, attributes map[string]any) (PrefixRule, error) {
	if text == "any" {
		return PrefixRule{Prefix: text}, nil
	}
	prefix, err := netip.ParsePrefix(text)
	if err != nil || !prefix.Addr().Is4() {
		return PrefixRule{}, fmt.Errorf("prefix %q is not IPv4", text)
	}
	rule := PrefixRule{Prefix: prefix.Masked().String()}
	for name, value := range attributes {
		// Ignoring any other condition (e.g. min-prefix-len) could widen the rule.
		if name != "max-prefix-len" {
			return PrefixRule{}, errUnsupportedPolicy
		}
		maxLength, err := integerValue(value)
		if err != nil || maxLength < prefix.Bits() || maxLength > 32 {
			return PrefixRule{}, fmt.Errorf("prefix %s max-prefix-len %v is invalid", text, value)
		}
		if maxLength > prefix.Bits() {
			rule.MaxLength = maxLength
		}
	}
	return rule, nil
}

// hostPolicy renders each host's inbound filter (NICo's prefix lists, communities stripped,
// deny by default) and an outbound deny, as HBN advertises nothing to hosts.
func hostPolicy(peers []HostPeer) string {
	if len(peers) == 0 {
		return ""
	}
	var config strings.Builder
	for index, peer := range peers {
		for list, rules := range peer.Filters {
			name := fmt.Sprintf("HOST-IN-%d-%d", index, list)
			for sequence, rule := range rules {
				action := "deny"
				if rule.Permit {
					action = "permit"
				}
				fmt.Fprintf(&config, "ip prefix-list %s seq %d %s %s", name, (sequence+1)*5, action, rule.Prefix)
				if rule.MaxLength > 0 {
					fmt.Fprintf(&config, " le %d", rule.MaxLength)
				}
				config.WriteString("\n")
			}
			fmt.Fprintf(&config, "route-map HOST-IN-%d permit %d\n match ip address prefix-list %s\n set community none\n set large-community none\nexit\n", index, (list+1)*10, name)
		}
		fmt.Fprintf(&config, "route-map HOST-IN-%d deny 65535\nexit\n", index)
	}
	config.WriteString("route-map HOST-OUT deny 10\nexit\n")
	return config.String()
}
