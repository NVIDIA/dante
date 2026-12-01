// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// EnsureSimulatorSite creates a REST Site using the normal provider API. Its
// description records a stable operator-supplied deployment identity, allowing
// safe reruns without adopting an unrelated site with the same name. Pairing the
// site agent is a separate operation; Pending is never reported as Registered.
func (s *MachineFlowSession) EnsureSimulatorSite(ctx context.Context, name, deploymentID string, protectedSiteIDs []string) (MachineFlowSite, []LifecycleOperationResult, error) {
	name, deploymentID = strings.TrimSpace(name), strings.TrimSpace(deploymentID)
	if !safeSiteValue.MatchString(name) || len(name) < 2 || len(name) > 256 || !safeSiteValue.MatchString(deploymentID) {
		return MachineFlowSite{}, nil, fmt.Errorf("simulator site requires a valid name and deployment identity")
	}
	marker := "DANTE simulator deployment: " + deploymentID
	if s.dryRun {
		return MachineFlowSite{ID: "dry-run-" + deploymentID, Name: name, Status: "Pending"}, []LifecycleOperationResult{dryRunMachineFlowOperation("create-simulator-site", http.MethodPost, "/v2/org/{org}/nico/site", "site", "dry-run-"+deploymentID)}, nil
	}
	op, err := validateMachineFlowOpenAPIOperations(s.req, "validate-site-registration-contract", "Site registration operations present", "site registration", []machineFlowOpenAPIOperation{
		{method: http.MethodGet, route: "/v2/org/{org}/nico/site"},
		{method: http.MethodPost, route: "/v2/org/{org}/nico/site"},
		{method: http.MethodGet, route: "/v2/org/{org}/nico/site/{siteId}"},
	})
	if err != nil {
		return MachineFlowSite{}, []LifecycleOperationResult{op}, err
	}
	type siteRecord struct {
		MachineFlowSite
		Description string `json:"description"`
	}
	operations := []LifecycleOperationResult{op}
	var matches []siteRecord
	for page := 1; page <= 1000; page++ {
		var records []siteRecord
		op, err := s.doJSON(ctx, "list-simulator-sites", http.MethodGet, fmt.Sprintf("/site?pageSize=100&pageNumber=%d", page), "/v2/org/{org}/nico/site", nil, []int{http.StatusOK}, &records)
		operations = append(operations, op)
		if err != nil {
			return MachineFlowSite{}, operations, err
		}
		for _, site := range records {
			if site.Name == name {
				matches = append(matches, site)
			}
		}
		if len(records) < 100 {
			break
		}
		if page == 1000 {
			return MachineFlowSite{}, operations, fmt.Errorf("site inventory exceeded pagination limit")
		}
	}
	verify := func(site siteRecord) error {
		if site.ID == "" || site.Name != name || site.Description != marker {
			return fmt.Errorf("site identity or deployment ownership does not match")
		}
		for _, id := range protectedSiteIDs {
			if site.ID == id {
				return fmt.Errorf("refusing to use a protected site")
			}
		}
		return nil
	}
	if len(matches) > 1 {
		return MachineFlowSite{}, operations, fmt.Errorf("simulator site name is ambiguous")
	}
	var site siteRecord
	if len(matches) == 1 {
		site = matches[0]
	} else {
		op, err := s.doJSON(ctx, "create-simulator-site", http.MethodPost, "/site", "/v2/org/{org}/nico/site", map[string]string{"name": name, "description": marker}, []int{http.StatusCreated}, &site)
		operations = append(operations, op)
		if err != nil {
			return MachineFlowSite{}, operations, fmt.Errorf("site creation was not confirmed; rerun to inspect existing state: %w", err)
		}
	}
	if err := verify(site); err != nil {
		return MachineFlowSite{}, operations, err
	}
	var observed siteRecord
	op, err = s.doJSON(ctx, "verify-simulator-site", http.MethodGet, "/site/"+url.PathEscape(site.ID), "/v2/org/{org}/nico/site/{siteId}", nil, []int{http.StatusOK}, &observed)
	operations = append(operations, op)
	if err != nil {
		return MachineFlowSite{}, operations, err
	}
	if err = verify(observed); err != nil {
		return MachineFlowSite{}, operations, err
	}
	if observed.ID != site.ID {
		return MachineFlowSite{}, operations, fmt.Errorf("site readback returned a different identity")
	}
	return observed.MachineFlowSite, operations, nil
}

// EnableSimulatorFlow supports deployments where providers explicitly enable
// Flow. Newer deployments report this capability through site-agent inventory;
// operators opt in only for a REST contract that admits provider updates.
func (s *MachineFlowSession) EnableSimulatorFlow(ctx context.Context, siteID, name, deploymentID string) ([]LifecycleOperationResult, error) {
	if s.dryRun {
		return []LifecycleOperationResult{dryRunMachineFlowOperation("enable-simulator-flow", http.MethodPatch, "/v2/org/{org}/nico/site/{siteId}", "site", siteID)}, nil
	}
	type record struct {
		ID, Name, Description string
		Capabilities          struct{ Flow bool }
	}
	var site record
	path := "/site/" + url.PathEscape(siteID)
	op, err := s.doJSON(ctx, "verify-flow-site-owner", http.MethodGet, path, "/v2/org/{org}/nico/site/{siteId}", nil, []int{http.StatusOK}, &site)
	ops := []LifecycleOperationResult{op}
	if err != nil {
		return ops, err
	}
	if site.ID != siteID || site.Name != name || site.Description != "DANTE simulator deployment: "+deploymentID {
		return ops, fmt.Errorf("site ownership for Flow capability does not match")
	}
	if site.Capabilities.Flow {
		return ops, nil
	}
	op, err = s.doJSON(ctx, "enable-simulator-flow", http.MethodPatch, path, "/v2/org/{org}/nico/site/{siteId}", map[string]any{"capabilities": map[string]any{"flow": true}}, []int{http.StatusOK}, nil)
	ops = append(ops, op)
	if err != nil {
		return ops, err
	}
	op, err = s.doJSON(ctx, "verify-simulator-flow", http.MethodGet, path, "/v2/org/{org}/nico/site/{siteId}", nil, []int{http.StatusOK}, &site)
	ops = append(ops, op)
	if err != nil {
		return ops, err
	}
	if !site.Capabilities.Flow {
		return ops, fmt.Errorf("unconfirmed Flow capability update")
	}
	return ops, nil
}
