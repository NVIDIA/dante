// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	_ "embed"
	"strconv"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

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
