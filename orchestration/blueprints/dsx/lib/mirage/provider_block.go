// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

type providerBlock struct {
	ID, SiteID, Name, Prefix, Status, ProtocolVersion, RoutingType string
	PrefixLength                                                   int
	TenantID                                                       *string
}

// EnsureProviderIPv4Block supplies the address space used by the live workshop's IP allocation.
func EnsureProviderIPv4Block(ctx context.Context, session *nico.MachineFlowSession, site, cidr string) (string, error) {
	network, err := netip.ParsePrefix(cidr)
	if err != nil || !network.Addr().Is4() || network.Masked() != network || network.Bits() > 26 {
		return "", fmt.Errorf("workshop provider_ipv4_cidr %q must be an aligned IPv4 network large enough for a /26 allocation", cidr)
	}
	if session.IsDryRun() {
		return "", nil
	}
	if _, err := uuid.Parse(site); err != nil {
		return "", fmt.Errorf("workshop provider block requires a valid site ID: %w", err)
	}
	const route = "/v2/org/{org}/nico/ipblock"
	name := "workshop-" + site + "-provider-ipv4"
	var match providerBlock
	for page := 1; ; page++ {
		var rows []providerBlock
		path := fmt.Sprintf("/ipblock?siteId=%s&pageNumber=%d&pageSize=100", url.QueryEscape(site), page)
		_, err := session.DoJSON(ctx, "list-workshop-ipblocks", http.MethodGet, path, route, nil, []int{http.StatusOK}, &rows)
		if err != nil {
			return "", err
		}
		for _, row := range rows {
			if row.SiteID != site {
				return "", fmt.Errorf("IP block listing returned another site")
			}
			if row.TenantID != nil || row.ProtocolVersion != "IPv4" {
				continue
			}
			other, err := netip.ParsePrefix(fmt.Sprintf("%s/%d", row.Prefix, row.PrefixLength))
			if err != nil {
				return "", fmt.Errorf("invalid provider prefix for IP block %s: %w", row.ID, err)
			}
			if other == network && row.RoutingType == "DatacenterOnly" {
				if match.ID != "" || row.ID == "" {
					return "", fmt.Errorf("ambiguous provider IPv4 block for %s", network)
				}
				match = row
			} else if row.Name == name || network.Overlaps(other) {
				return "", fmt.Errorf("configured provider range %s conflicts with IP block %s (%s)", network, row.ID, other)
			}
		}
		if len(rows) < 100 {
			break
		}
	}
	if match.ID == "" {
		body := map[string]any{"siteId": site, "name": name, "prefix": network.Addr().String(), "prefixLength": network.Bits(), "routingType": "DatacenterOnly", "protocolVersion": "IPv4"}
		_, err = session.DoJSON(ctx, "create-workshop-ipblock", http.MethodPost, "/ipblock", route, body, []int{http.StatusCreated}, &match)
		if err != nil {
			return "", fmt.Errorf("create provider IPv4 block %s: %w", network, err)
		}
	}
	id := match.ID
	if _, err := uuid.Parse(id); err != nil {
		return "", fmt.Errorf("invalid provider IP block ID: %w", err)
	}
	for {
		var current providerBlock
		_, err = session.DoJSON(ctx, "verify-workshop-ipblock", http.MethodGet, "/ipblock/"+id, route+"/{id}", nil, []int{http.StatusOK}, &current)
		if err != nil {
			return "", err
		}
		if current.ID != id || current.SiteID != site || current.TenantID != nil || current.ProtocolVersion != "IPv4" || current.RoutingType != "DatacenterOnly" || current.Prefix != network.Addr().String() || current.PrefixLength != network.Bits() {
			return "", fmt.Errorf("provider IP block %s does not match site %s and range %s", id, site, network)
		}
		switch current.Status {
		case "Ready":
			return id, nil
		case "Pending", "Provisioning":
		default:
			return "", fmt.Errorf("provider IP block %s entered status %q", id, current.Status)
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("wait for provider IP block %s: %w", id, ctx.Err())
		case <-time.After(2 * time.Second):
		}
	}
}
