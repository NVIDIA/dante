// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"strings"
	"testing"

	miragetypes "github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
)

func TestNativeUnderlayCarriesSiteDomainAndGateway(t *testing.T) {
	r := sourceNetworkDefaults(Request{Name: "test", BMCNetwork: "198.18.0.0/20", HostNetwork: "198.19.0.0/20",
		SharedSiteAgentNamespace: "site", AdminNetwork: "192.168.49.192/28", RedfishProviders: map[string]string{"dpu-bmc": "rust"}})
	domain := map[string]any{"value": "6e0654dd-5042-41c4-8519-78d9a955ef80"}
	segments := []any{map[string]any{"config": map[string]any{"segmentType": "ADMIN", "subdomainId": domain,
		"prefixes": []any{map[string]any{"prefix": "192.168.49.0/24", "gateway": "192.168.49.1"}}}}}
	c := Client{StartHostScouts: func(context.Context, string, string, []miragetypes.ScoutBoot) error { return nil },
		RPC: func(_ context.Context, method string, _ map[string]any) (map[string]any, error) {
			switch method {
			case "FindNetworkSegmentIds":
				return map[string]any{"networkSegmentsIds": []any{"id"}}, nil
			case "FindNetworkSegmentsByIds":
				return map[string]any{"networkSegments": segments}, nil
			default:
				return nil, nil
			}
		}}
	creates, _, err := c.enrollmentPlan(context.Background(), r, plan{})
	if err != nil {
		t.Fatal(err)
	}
	var underlay map[string]any
	for _, s := range creates {
		if s["name"] == "test-dpu" {
			underlay = s
		}
	}
	if obj(underlay["subdomainId"])["value"] != domain["value"] || obj(array(underlay["prefixes"])[0])["gateway"] != "198.20.15.254" {
		t.Fatalf("incorrect DHCP segment: %v", underlay)
	}
	segments = append(segments, map[string]any{"metadata": map[string]any{"name": "test-dpu"}, "config": map[string]any{"segmentType": "UNDERLAY", "prefixes": underlay["prefixes"]}})
	if _, _, err = c.enrollmentPlan(context.Background(), r, plan{}); err == nil || !strings.Contains(err.Error(), "DHCP domain") {
		t.Fatalf("expected retained segment error, got %v", err)
	}
}
