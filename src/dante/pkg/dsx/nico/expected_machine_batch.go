// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico

import (
	"context"
	"fmt"
	"golang.org/x/sync/errgroup"
	"net/http"
)

// Batch creation is sequential at the batch level: NICo versions derive a
// workflow ID from site and batch size, so concurrent equal-sized batches clash.
func (s *MachineFlowSession) createExpectedMachineBatch(ctx context.Context, specs []ExpectedResourceSpec, concurrency int) ([]ExpectedResourceResult, []LifecycleOperationResult, error) {
	definition := expectedResourceDefinitions[ExpectedMachineResource]
	payload := make([]map[string]any, len(specs))
	for i, spec := range specs {
		payload[i] = expectedResourceCreatePayload(spec, definition)
	}
	var created []map[string]any
	op, err := s.doJSON(ctx, "create-expected-machine-batch", http.MethodPost, "/expected-machine/batch", "/v2/org/{org}/nico/expected-machine/batch", payload, []int{http.StatusCreated}, &created)
	ops := []LifecycleOperationResult{op}
	if err != nil {
		return nil, ops, fmt.Errorf("batch creation not confirmed; inspect current inventory before retrying: %w", err)
	}
	if len(created) != len(specs) {
		return nil, ops, fmt.Errorf("batch response count does not match requested inventory")
	}
	ids := make([]string, len(specs))
	for i, spec := range specs {
		matches := findExpectedResource(created, spec, definition)
		if len(matches) != 1 || expectedResourceID(matches[0]) == "" {
			return nil, ops, fmt.Errorf("batch response has an ambiguous or missing machine identity")
		}
		ids[i] = expectedResourceID(matches[0])
	}
	results := make([]*ExpectedResourceResult, len(specs))
	readOps := make([][]LifecycleOperationResult, len(specs))
	group := new(errgroup.Group)
	group.SetLimit(concurrency)
	for i, spec := range specs {
		i, spec := i, spec
		group.Go(func() error {
			session := *s
			result, observations, err := session.readAndVerifyExpectedResource(ctx, spec, definition, ids[i], nil, ExpectedResourceCreated)
			readOps[i] = observations
			if err == nil {
				results[i] = &result
			}
			return err
		})
	}
	err = group.Wait()
	verified := []ExpectedResourceResult{}
	for i, r := range results {
		ops = append(ops, readOps[i]...)
		if r != nil {
			verified = append(verified, *r)
		}
	}
	return verified, ops, err
}
