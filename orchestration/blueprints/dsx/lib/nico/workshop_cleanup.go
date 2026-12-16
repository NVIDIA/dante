// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type workshopCleanupResource struct{ kind, id string }

// CleanupSimulatorWorkshop removes lesson resources only after validating the
// dedicated site's ownership and the entire cleanup scope. Shared OS/SSH
// resources require the registration-specific workshop name prefix.
func (s *MachineFlowSession) CleanupSimulatorWorkshop(ctx context.Context, siteID, name, deploymentID string, protected []string) ([]LifecycleOperationResult, error) {
	if _, err := uuid.Parse(siteID); err != nil || name == "" || deploymentID == "" || !safeSiteValue.MatchString(name) || !safeSiteValue.MatchString(deploymentID) {
		return nil, fmt.Errorf("cleanup requires an explicit workshop site identity")
	}
	for _, id := range protected {
		if id == siteID {
			return nil, fmt.Errorf("refusing cleanup of a protected site")
		}
	}
	if _, ok := ctx.Deadline(); !ok {
		return nil, fmt.Errorf("workshop cleanup requires a bounded deadline")
	}
	if s.dryRun {
		return []LifecycleOperationResult{dryRunMachineFlowOperation("cleanup-workshop-resources", http.MethodDelete, "/v2/org/{org}/nico/instance/{instanceId}", "site", siteID)}, nil
	}
	var site struct{ ID, Name, Description string }
	op, err := s.doJSON(ctx, "verify-workshop-cleanup-owner", http.MethodGet, "/site/"+url.PathEscape(siteID), "/v2/org/{org}/nico/site/{siteId}", nil, []int{http.StatusOK}, &site)
	ops := []LifecycleOperationResult{op}
	if err != nil {
		return ops, err
	}
	if site.ID != siteID || site.Name != name || site.Description != "DANTE simulator deployment: "+deploymentID {
		return ops, fmt.Errorf("workshop cleanup ownership does not match")
	}
	prefix := "workshop-" + siteID + "-"
	plan := []workshopCleanupResource{}
	var sshKeyGroups []map[string]any
	// Network dependencies must be released before allocations can return their
	// derived address blocks. No writes occur until all collections are checked.
	// Expected machines must disappear before the pinned REST site cascade
	// purges their referenced machines. Switch/shelf declarations are checked
	// here but left to that cascade: individual DELETE calls reach Core, where
	// discovered components still reference their expected BMC MACs.
	for _, kind := range []string{"instance", "sshkeygroup", "operating-system", "sshkey", "vpc-prefix", "subnet", "vpc", "network-security-group", "allocation", "expected-machine", "expected-switch", "expected-power-shelf", "expected-rack"} {
		global := kind == "sshkeygroup" || kind == "operating-system" || kind == "sshkey"
		for page := 1; page <= 100; page++ {
			query := url.Values{"pageNumber": {fmt.Sprint(page)}, "pageSize": {"100"}}
			unfiltered := global || kind == "instance" || kind == "vpc-prefix" || kind == "subnet"
			if !unfiltered {
				query.Set("siteId", siteID)
			}
			var rows []map[string]any
			op, err = s.doJSON(ctx, "inspect-workshop-"+kind, http.MethodGet, "/"+kind+"?"+query.Encode(), "/v2/org/{org}/nico/"+kind, nil, []int{http.StatusOK}, &rows)
			ops = append(ops, op)
			if err != nil {
				return ops, err
			}
			if rows == nil {
				return ops, fmt.Errorf("workshop %s listing is not an array", kind)
			}
			for _, row := range rows {
				// SSHKey responses do not expose their group associations. Keep
				// every visible group, including groups outside the delete scope.
				if kind == "sshkeygroup" {
					sshKeyGroups = append(sshKeyGroups, row)
				}
				if !global && unfiltered {
					owner, ok := row["siteId"].(string)
					if !ok || owner == "" {
						return ops, fmt.Errorf("workshop %s listing has ambiguous ownership", kind)
					}
					if owner != siteID {
						continue
					}
				}
				resourceName, _ := row["name"].(string)
				if global && !strings.HasPrefix(resourceName, prefix) {
					continue
				}
				id, _ := row["id"].(string)
				if _, err := uuid.Parse(id); err != nil {
					return ops, fmt.Errorf("workshop %s resource has no valid UUID", kind)
				}
				if !global && row["siteId"] != siteID {
					return ops, fmt.Errorf("workshop %s listing contains a resource from another site", kind)
				}
				if global && !workshopAssociationsOwned(row, siteID) {
					return ops, fmt.Errorf("workshop %s resource is shared with another site or has invalid associations", kind)
				}
				if kind == "sshkey" {
					if err := workshopSSHKeyReferencesOwned(sshKeyGroups, id, siteID, prefix); err != nil {
						return ops, err
					}
				}
				if kind == "expected-switch" || kind == "expected-power-shelf" {
					continue
				}
				plan = append(plan, workshopCleanupResource{kind, id})
			}
			if len(rows) < 100 {
				break
			}
			if page == 100 {
				return ops, fmt.Errorf("workshop %s listing exceeded the bounded inventory scan", kind)
			}
		}
	}
	for _, resource := range plan {
		path := "/" + resource.kind + "/" + url.PathEscape(resource.id)
		evidence := "/v2/org/{org}/nico/" + resource.kind + "/{id}"
		var current map[string]any
		op, err = s.doJSON(ctx, "observe-workshop-before-delete", http.MethodGet, path, evidence, nil, []int{http.StatusOK, http.StatusNotFound}, &current)
		ops = append(ops, op)
		if err != nil {
			return ops, err
		}
		if op.StatusCode == http.StatusNotFound {
			continue
		}
		if current["id"] != resource.id || (!strings.HasPrefix(fmt.Sprint(current["name"]), prefix) && (resource.kind == "sshkeygroup" || resource.kind == "operating-system" || resource.kind == "sshkey")) || (resource.kind != "sshkeygroup" && resource.kind != "operating-system" && resource.kind != "sshkey" && current["siteId"] != siteID) {
			return ops, fmt.Errorf("workshop resource ownership changed before deletion")
		}
		if (resource.kind == "sshkeygroup" || resource.kind == "operating-system" || resource.kind == "sshkey") && !workshopAssociationsOwned(current, siteID) {
			return ops, fmt.Errorf("workshop resource associations changed before deletion")
		}
		if resource.kind == "sshkey" {
			groups, observations, err := s.inspectWorkshopSSHKeyGroups(ctx)
			ops = append(ops, observations...)
			if err != nil {
				return ops, err
			}
			if err := workshopSSHKeyReferencesOwned(groups, resource.id, siteID, prefix); err != nil {
				return ops, err
			}
		}
		status, _ := current["status"].(string)
		if status != "Deleting" && status != "Terminating" && status != "Terminated" {
			op, err = s.doJSON(ctx, "delete-workshop-"+resource.kind, http.MethodDelete, path, evidence, nil, []int{http.StatusOK, http.StatusAccepted, http.StatusNoContent, http.StatusNotFound}, nil)
			ops = append(ops, op)
			if err != nil {
				return ops, fmt.Errorf("workshop deletion stopped after an uncertain or rejected response; reconcile the resource before resuming: %w", err)
			}
		}
		for {
			op, err = s.doJSON(ctx, "verify-workshop-"+resource.kind+"-deleted", http.MethodGet, path, evidence, nil, []int{http.StatusOK, http.StatusNotFound}, nil)
			ops = append(ops, op)
			if err != nil {
				return ops, err
			}
			if op.StatusCode == http.StatusNotFound {
				break
			}
			select {
			case <-ctx.Done():
				return ops, fmt.Errorf("workshop %s deletion did not finish: %w", resource.kind, ctx.Err())
			case <-time.After(2 * time.Second):
			}
		}
	}
	return ops, nil
}

// Re-read group references after earlier group deletions and immediately before
// deleting a key. The key endpoint itself cannot reveal changed sharing.
func (s *MachineFlowSession) inspectWorkshopSSHKeyGroups(ctx context.Context) ([]map[string]any, []LifecycleOperationResult, error) {
	var groups []map[string]any
	var ops []LifecycleOperationResult
	for page := 1; page <= 100; page++ {
		query := url.Values{"pageNumber": {fmt.Sprint(page)}, "pageSize": {"100"}}
		var rows []map[string]any
		op, err := s.doJSON(ctx, "verify-workshop-ssh-key-references", http.MethodGet, "/sshkeygroup?"+query.Encode(), "/v2/org/{org}/nico/sshkeygroup", nil, []int{http.StatusOK}, &rows)
		ops = append(ops, op)
		if err != nil {
			return nil, ops, err
		}
		if rows == nil {
			return nil, ops, fmt.Errorf("workshop SSH key group listing is not an array")
		}
		groups = append(groups, rows...)
		if len(rows) < 100 {
			return groups, ops, nil
		}
	}
	return nil, ops, fmt.Errorf("workshop SSH key group listing exceeded the bounded inventory scan")
}

func workshopSSHKeyReferencesOwned(groups []map[string]any, keyID, siteID, prefix string) error {
	for _, group := range groups {
		keys, ok := group["sshKeys"].([]any)
		if !ok {
			return fmt.Errorf("cannot prove workshop SSH key ownership: group key references are missing or invalid")
		}
		for _, value := range keys {
			key, ok := value.(map[string]any)
			if !ok {
				return fmt.Errorf("cannot prove workshop SSH key ownership: group key reference is invalid")
			}
			id, ok := key["id"].(string)
			if _, err := uuid.Parse(id); !ok || err != nil {
				return fmt.Errorf("cannot prove workshop SSH key ownership: group key reference has no valid UUID")
			}
			if id != keyID {
				continue
			}
			name, _ := group["name"].(string)
			_, associationsPresent := group["siteAssociations"].([]any)
			if !strings.HasPrefix(name, prefix) || !associationsPresent || !workshopAssociationsOwned(group, siteID) {
				return fmt.Errorf("refusing to delete workshop SSH key referenced by a group outside its exclusive workshop scope")
			}
		}
	}
	return nil
}

// Both request-shaped IDs and response-shaped nested site summaries are checked.
func workshopAssociationsOwned(row map[string]any, siteID string) bool {
	for _, key := range []string{"siteIds", "siteAssociations"} {
		raw, present := row[key]
		if !present || raw == nil {
			continue
		}
		values, ok := raw.([]any)
		if !ok {
			return false
		}
		for _, value := range values {
			id, _ := value.(string)
			if association, ok := value.(map[string]any); ok {
				id, _ = association["siteId"].(string)
				if site, ok := association["site"].(map[string]any); ok {
					id, _ = site["id"].(string)
				}
			}
			if id != siteID {
				return false
			}
		}
	}
	return true
}
