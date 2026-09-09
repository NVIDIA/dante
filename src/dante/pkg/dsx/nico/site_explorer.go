// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	_ "embed"
	"strconv"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// ListSiteExplorerEndpoints observes the Core-owned exploration records for a Site.
func (s *MachineFlowSession) ListSiteExplorerEndpoints(ctx context.Context, siteID string) ([]SiteExplorerEndpoint, LifecycleOperationResult, error) {
	siteID = strings.TrimSpace(siteID)
	if siteID == "" {
		return nil, LifecycleOperationResult{}, fmt.Errorf("list Site Explorer endpoints requires a Site id")
	}
	if s.dryRun {
		endpoint := SiteExplorerEndpoint{Address: "192.168.50.250", Report: SiteExplorerEndpointReport{MachineID: "dry-run-machine-1"}}
		return []SiteExplorerEndpoint{endpoint}, dryRunMachineFlowOperation("list-site-explorer-endpoints", http.MethodGet, "/v2/org/{org}/nico/site-explorer/endpoint?siteId={siteId}&pageSize=100", "site-explorer-endpoint", endpoint.Address), nil
	}
	requestPath := "/site-explorer/endpoint?siteId=" + url.QueryEscape(siteID) + "&pageSize=100"
	var endpoints []SiteExplorerEndpoint
	op, err := s.doJSON(ctx, "list-site-explorer-endpoints", http.MethodGet, requestPath, "/v2/org/{org}/nico/site-explorer/endpoint?siteId={siteId}&pageSize=100", nil, []int{http.StatusOK}, &endpoints)
	op.ResourceType = "site-explorer-endpoint"
	return endpoints, op, err
}

// TriggerSiteExplorerEndpointAction requests one supported operator action for
// an explicit BMC address. ReExplore is used after DANTE has installed the
// StratumSIM proxy and Expected Machine intent.
func (s *MachineFlowSession) TriggerSiteExplorerEndpointAction(ctx context.Context, siteID, address, action string) (LifecycleOperationResult, error) {
	siteID, address, action = strings.TrimSpace(siteID), strings.TrimSpace(address), strings.TrimSpace(action)
	if siteID == "" || address == "" || !slices.Contains([]string{"ClearError", "ReExplore"}, action) {
		return LifecycleOperationResult{}, fmt.Errorf("Site Explorer endpoint action requires a Site id, endpoint address, and ClearError or ReExplore")
	}
	if s.dryRun {
		return dryRunMachineFlowOperation("site-explorer-endpoint-"+strings.ToLower(action), http.MethodPost, "/v2/org/{org}/nico/site-explorer/endpoint/action", "site-explorer-endpoint", address), nil
	}
	payload := map[string]any{"siteId": siteID, "action": action, "target": "EndpointIds", "endpointIds": []string{address}}
	op, err := s.doJSON(ctx, "site-explorer-endpoint-"+strings.ToLower(action), http.MethodPost, "/site-explorer/endpoint/action", "/v2/org/{org}/nico/site-explorer/endpoint/action", payload, []int{http.StatusOK}, nil)
	op.ResourceType, op.ResourceID = "site-explorer-endpoint", address
	return op, err
}

//go:embed assets/set-site-explorer-machine-creation.sh
var persistSiteExplorerMachineCreationScript string

func (c Client) persistSiteExplorerMachineCreation(enabled bool) error {
	return c.runBash("", "NICO_MACHINE_CREATION_ENABLED="+strconv.FormatBool(enabled)+"\n"+persistSiteExplorerMachineCreationScript)
}
