// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"net/url"
)

// RetireSimulatorSite uses NICo's supported asynchronous site cascade. It
// refuses sites with tenant instances or allocations: callers must clean up
// those resources and verify their disappearance before retiring ingestion.
// Acceptance is returned separately from the caller's terminal verification.
func (s *MachineFlowSession) RetireSimulatorSite(ctx context.Context, siteID, name, deploymentID string, protected []string) ([]LifecycleOperationResult, error) {
	if _, err := uuid.Parse(siteID); err != nil || !safeSiteValue.MatchString(name) || !safeSiteValue.MatchString(deploymentID) || name == "" || deploymentID == "" {
		return nil, fmt.Errorf("retirement requires an explicit site UUID, name and deployment identity")
	}
	for _, id := range protected {
		if id == siteID {
			return nil, fmt.Errorf("refusing to retire a protected site")
		}
	}
	if s.dryRun {
		return []LifecycleOperationResult{dryRunMachineFlowOperation("retire-simulator-site", http.MethodDelete, "/v2/org/{org}/nico/site/{siteId}", "site", siteID)}, nil
	}
	var site struct{ ID, Name, Description string }
	path := "/site/" + url.PathEscape(siteID)
	op, err := s.doJSON(ctx, "verify-site-retirement-owner", http.MethodGet, path, "/v2/org/{org}/nico/site/{siteId}", nil, []int{http.StatusOK}, &site)
	ops := []LifecycleOperationResult{op}
	if err != nil {
		return ops, err
	}
	if site.ID != siteID || site.Name != name || site.Description != "DANTE simulator deployment: "+deploymentID {
		return ops, fmt.Errorf("site retirement ownership does not match")
	}
	for _, resource := range []string{"instance", "allocation"} {
		empty, err := s.SiteCollectionEmpty(ctx, resource, siteID)
		if err != nil {
			return ops, err
		}
		if !empty {
			return ops, fmt.Errorf("delete workshop %s resources and verify disappearance before retiring the site", resource)
		}
	}
	op, err = s.doJSON(ctx, "retire-simulator-site", http.MethodDelete, path+"?purgeMachines=true", "/v2/org/{org}/nico/site/{siteId}", nil, []int{http.StatusAccepted}, nil)
	ops = append(ops, op)
	return ops, err
}
