// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"golang.org/x/sync/errgroup"
	"net/http"
	"strings"
	"sync"
)

type ExpectedInventoryOptions struct {
	Concurrency      int
	MachineBatchSize int
}

// ReconcileExpectedInventory validates a complete site inventory before any
// writes, then lists each resource collection once. It never deletes records or
// changes another site's inventory. A partial failure returns completed results;
// rerunning reads current state before resuming through the regular reconciler.
func (s *MachineFlowSession) ReconcileExpectedInventory(ctx context.Context, siteID string, protectedSiteIDs []string, input []ExpectedResourceSpec, options ...ExpectedInventoryOptions) ([]ExpectedResourceResult, []LifecycleOperationResult, error) {
	concurrency := 1
	batchSize := 0
	if len(options) > 1 {
		return nil, nil, fmt.Errorf("only one inventory options value is accepted")
	}
	if len(options) == 1 {
		concurrency = options[0].Concurrency
		batchSize = options[0].MachineBatchSize
	}
	if batchSize < 0 || batchSize > 100 {
		return nil, nil, fmt.Errorf("machine batch size must be between 0 and 100")
	}
	if concurrency < 1 || concurrency > 32 {
		return nil, nil, fmt.Errorf("inventory concurrency must be between 1 and 32")
	}
	siteID = strings.TrimSpace(siteID)
	if siteID == "" || len(input) == 0 || len(input) > 20000 {
		return nil, nil, fmt.Errorf("expected inventory requires one site and 1 to 20000 resources")
	}
	for _, protected := range protectedSiteIDs {
		if siteID == strings.TrimSpace(protected) {
			return nil, nil, fmt.Errorf("refusing to enroll inventory into a protected site")
		}
	}
	specs := append([]ExpectedResourceSpec(nil), input...)
	definitions := make(map[ExpectedResourceKind]expectedResourceDefinition)
	identities := make(map[string]bool)
	for i := range specs {
		spec := &specs[i]
		// Prepared inventory precedes site registration. Bind unscoped records
		// to the explicit import target, while rejecting any conflicting scope.
		if strings.TrimSpace(spec.SiteID) == "" {
			spec.SiteID = siteID
		}
		definition, err := normalizeExpectedResourceSpec(spec)
		if err != nil {
			return nil, nil, fmt.Errorf("inventory item %d: %w", i+1, err)
		}
		if spec.Kind == ExpectedSwitchResource && !s.dryRun {
			if err := adaptExpectedSwitchInterfaces(s.req.OpenAPISpec, spec.Desired); err != nil {
				return nil, nil, fmt.Errorf("inventory item %d: %w", i+1, err)
			}
		}
		if spec.SiteID != siteID {
			return nil, nil, fmt.Errorf("inventory item %d belongs to another site", i+1)
		}
		// A BMC cannot identify two different kinds of equipment in one site.
		key := "bmc:" + strings.ToLower(spec.ManagementMAC)
		if spec.Kind == ExpectedRackResource {
			key = "rack:" + spec.RackID
		}
		if identities[key] {
			return nil, nil, fmt.Errorf("inventory item %d repeats a management identity", i+1)
		}
		identities[key] = true
		definitions[spec.Kind] = definition
	}
	var operations []LifecycleOperationResult
	if !s.dryRun {
		// Validate every selected API contract before the first collection or write.
		for _, kind := range []ExpectedResourceKind{ExpectedRackResource, ExpectedMachineResource, ExpectedSwitchResource, ExpectedPowerShelfResource} {
			if definition, ok := definitions[kind]; ok {
				op, err := validateExpectedResourceOpenAPIContract(s.req, definition)
				operations = append(operations, op)
				if err != nil {
					return nil, operations, err
				}
			}
		}
	}
	if batchSize > 0 && !s.dryRun {
		if _, exists := definitions[ExpectedMachineResource]; exists {
			op, err := validateMachineFlowOpenAPIOperations(s.req, "validate-machine-batch-contract", "Machine batch creation available", "machine batch", []machineFlowOpenAPIOperation{{method: http.MethodPost, route: "/v2/org/{org}/nico/expected-machine/batch"}})
			operations = append(operations, op)
			if err != nil {
				return nil, operations, err
			}
		}
	}
	inventory := make(map[ExpectedResourceKind][]map[string]any)
	for _, spec := range specs {
		if _, exists := inventory[spec.Kind]; exists || s.dryRun {
			continue
		}
		records, ops, err := s.listExpectedResources(ctx, spec, definitions[spec.Kind])
		operations = append(operations, ops...)
		if err != nil {
			return nil, operations, err
		}
		inventory[spec.Kind] = records
	}
	// Ambiguous remote identities also stop the entire batch before writes.
	for _, spec := range specs {
		if len(findExpectedResource(inventory[spec.Kind], spec, definitions[spec.Kind])) > 1 {
			return nil, operations, fmt.Errorf("%s stable identity resolved to multiple records", spec.Kind)
		}
	}
	slots := make([]*ExpectedResourceResult, len(specs))
	slotOps := make([][]LifecycleOperationResult, len(specs))
	completed := 0
	var mu sync.Mutex
	collect := func() ([]ExpectedResourceResult, []LifecycleOperationResult) {
		results := make([]ExpectedResourceResult, 0, completed)
		allOps := append([]LifecycleOperationResult(nil), operations...)
		for i, v := range slots {
			allOps = append(allOps, slotOps[i]...)
			if v != nil {
				results = append(results, *v)
			}
		}
		return results, allOps
	}
	// Rack registration must finish before equipment referring to those racks.
	for _, rackPhase := range []bool{true, false} {
		if !rackPhase && batchSize > 0 && !s.dryRun {
			pending := []int{}
			for i, spec := range specs {
				if spec.Kind == ExpectedMachineResource && len(findExpectedResource(inventory[spec.Kind], spec, definitions[spec.Kind])) == 0 {
					pending = append(pending, i)
				}
			}
			for start := 0; start < len(pending); start += batchSize {
				end := min(start+batchSize, len(pending))
				batch := make([]ExpectedResourceSpec, end-start)
				for j, index := range pending[start:end] {
					batch[j] = specs[index]
				}
				verified, ops, err := s.createExpectedMachineBatch(ctx, batch, concurrency)
				operations = append(operations, ops...)
				for _, v := range verified {
					for _, index := range pending[start:end] {
						if len(findExpectedResource([]map[string]any{v.Resource}, specs[index], definitions[ExpectedMachineResource])) == 1 {
							copy := v
							slots[index] = &copy
							completed++
							break
						}
					}
				}
				log.Info("Expected inventory progress", "completed", completed, "total", len(specs), "site_id", siteID)
				if err != nil {
					results, ops := collect()
					return results, ops, err
				}
			}
		}

		group, phaseCtx := errgroup.WithContext(ctx)
		group.SetLimit(concurrency)
		for i, spec := range specs {
			if slots[i] != nil || (spec.Kind == ExpectedRackResource) != rackPhase {
				continue
			}
			i, spec := i, spec
			group.Go(func() error {
				if err := phaseCtx.Err(); err != nil {
					return err
				}
				// Share synchronized token refresh while requests run independently.
				session := s
				definition := definitions[spec.Kind]
				matches := findExpectedResource(inventory[spec.Kind], spec, definition)
				var result ExpectedResourceResult
				var ops []LifecycleOperationResult
				var err error
				switch {
				case session.dryRun:
					result, ops, err = session.ReconcileExpectedResource(ctx, spec)
				case len(matches) == 0:
					result, ops, err = session.createExpectedResource(ctx, spec, definition, nil)
				default:
					result, ops, err = session.reconcileExistingExpectedResource(ctx, spec, definition, matches[0], nil, ExpectedResourceUnchanged, false)
				}
				slotOps[i] = ops
				if err != nil {
					return err
				}
				slots[i] = &result
				mu.Lock()
				completed++
				if completed%50 == 0 || completed == len(specs) {
					log.Info("Expected inventory progress", "completed", completed, "total", len(specs), "site_id", siteID)
				}
				mu.Unlock()
				return nil
			})
		}
		if err := group.Wait(); err != nil {
			results, ops := collect()
			return results, ops, err
		}
	}
	results, ops := collect()
	return results, ops, nil
}
