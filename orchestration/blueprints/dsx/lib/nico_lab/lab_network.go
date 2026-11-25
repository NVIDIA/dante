// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"strings"
)

const labNetworkReserveFirst uint64 = 5

type ipv4Span struct {
	start uint64
	end   uint64
}

func validateLabNetworks(adminCIDR, oobCIDR, internalRange, externalRange string) (string, string, error) {
	admin, err := parseLabIPv4CIDR("lab_admin_cidr", adminCIDR)
	if err != nil {
		return "", "", err
	}
	oob, err := parseLabIPv4CIDR("lab_oob_cidr", oobCIDR)
	if err != nil {
		return "", "", err
	}
	adminSpan := prefixSpan(admin)
	oobSpan := prefixSpan(oob)
	if spansOverlap(adminSpan, oobSpan) {
		return "", "", fmt.Errorf("lab_admin_cidr %s and lab_oob_cidr %s must not overlap", admin, oob)
	}

	internal, err := parseMetalLBIPv4Span("metallb_internal_range", internalRange)
	if err != nil {
		return "", "", err
	}
	external, err := parseMetalLBIPv4Span("metallb_external_range", externalRange)
	if err != nil {
		return "", "", err
	}
	if spansOverlap(internal, external) {
		return "", "", fmt.Errorf("metallb_internal_range and metallb_external_range must not overlap")
	}
	for _, network := range []struct {
		name string
		span ipv4Span
	}{
		{name: "lab_admin_cidr", span: adminSpan},
		{name: "lab_oob_cidr", span: oobSpan},
	} {
		if spansOverlap(network.span, internal) {
			return "", "", fmt.Errorf("%s must not overlap metallb_internal_range", network.name)
		}
		if spansOverlap(network.span, external) {
			return "", "", fmt.Errorf("%s must not overlap metallb_external_range", network.name)
		}
	}

	return admin.String(), oob.String(), nil
}

func parseLabIPv4CIDR(name, value string) (netip.Prefix, error) {
	value = strings.TrimSpace(value)
	prefix, err := netip.ParsePrefix(value)
	if err != nil || !prefix.Addr().Is4() {
		return netip.Prefix{}, fmt.Errorf("%s must be an IPv4 CIDR", name)
	}
	masked := prefix.Masked()
	if prefix.Addr() != masked.Addr() {
		return netip.Prefix{}, fmt.Errorf("%s must use its IPv4 network address; use %s", name, masked)
	}
	totalAddresses := uint64(1) << uint(32-masked.Bits())
	if totalAddresses <= labNetworkReserveFirst+1 {
		return netip.Prefix{}, fmt.Errorf(
			"%s must leave at least one allocatable address after reserve_first=%d and the IPv4 broadcast address",
			name, labNetworkReserveFirst,
		)
	}
	return masked, nil
}

func parseMetalLBIPv4Span(name, value string) (ipv4Span, error) {
	value = strings.TrimSpace(value)
	if startText, endText, found := strings.Cut(value, "-"); found {
		if strings.Contains(endText, "-") {
			return ipv4Span{}, fmt.Errorf("%s must be an IPv4 CIDR or start-end range", name)
		}
		start, err := netip.ParseAddr(strings.TrimSpace(startText))
		if err != nil || !start.Is4() {
			return ipv4Span{}, fmt.Errorf("%s must contain IPv4 addresses", name)
		}
		end, err := netip.ParseAddr(strings.TrimSpace(endText))
		if err != nil || !end.Is4() {
			return ipv4Span{}, fmt.Errorf("%s must contain IPv4 addresses", name)
		}
		span := ipv4Span{start: ipv4AddressNumber(start), end: ipv4AddressNumber(end)}
		if span.start > span.end {
			return ipv4Span{}, fmt.Errorf("%s IPv4 range start must not exceed its end", name)
		}
		return span, nil
	}

	prefix, err := netip.ParsePrefix(value)
	if err != nil || !prefix.Addr().Is4() {
		return ipv4Span{}, fmt.Errorf("%s must be an IPv4 CIDR or start-end range", name)
	}
	return prefixSpan(prefix.Masked()), nil
}

func prefixSpan(prefix netip.Prefix) ipv4Span {
	start := ipv4AddressNumber(prefix.Masked().Addr())
	size := uint64(1) << uint(32-prefix.Bits())
	return ipv4Span{start: start, end: start + size - 1}
}

func ipv4AddressNumber(address netip.Addr) uint64 {
	bytes := address.As4()
	return uint64(binary.BigEndian.Uint32(bytes[:]))
}

func spansOverlap(left, right ipv4Span) bool {
	return left.start <= right.end && right.start <= left.end
}
