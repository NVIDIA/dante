// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// EnableStratumSIMDatasetTokenRefresh refreshes authorization before requests
// during long dataset runs. It never retries a mutating request.
// Short-lived non-dataset machine-flow sessions keep their existing behavior.
func (s *MachineFlowSession) EnableStratumSIMDatasetTokenRefresh() {
	if s.dryRun {
		return
	}
	s.EnableTokenRefresh()
}

// Dataset association uses the API's machineIds batch contract and verifies
// every requested association. It never modifies a foreign instance type.
func (s *MachineFlowSession) ensureDatasetInstanceTypeAssociations(ctx context.Context, instanceTypeID string, ids []string) ([]nico.LifecycleOperationResult, error) {
	if s.dryRun {
		var ops []nico.LifecycleOperationResult
		for _, id := range ids {
			more, err := s.ensureMachineInstanceTypeAssociation(ctx, instanceTypeID, id)
			if err != nil {
				return ops, err
			}
			ops = append(ops, more...)
		}
		return ops, nil
	}
	path := "/instance/type/" + url.PathEscape(instanceTypeID) + "/machine"
	evidence := "/v2/org/{org}/nico/instance/type/{instanceTypeId}/machine"
	rows, ops, err := s.listNICoInstanceTypeAssociations(ctx, "list-dataset-machine-instance-type", instanceTypeID)
	if err != nil {
		return ops, err
	}
	found := map[string]bool{}
	for _, row := range rows {
		found[row.MachineID] = true
	}
	var missing []string
	for _, id := range ids {
		if !found[id] {
			missing = append(missing, id)
		}
	}
	for start := 0; start < len(missing); start += 64 {
		var created []nicoNamedResource
		op, err := s.doJSON(ctx, "associate-dataset-machines", http.MethodPost, path, evidence, map[string]any{"machineIds": missing[start:min(start+64, len(missing))]}, []int{http.StatusCreated}, &created)
		ops = append(ops, op)
		if err != nil {
			return ops, err
		}
	}
	rows, more, err := s.listNICoInstanceTypeAssociations(ctx, "verify-dataset-machine-instance-type", instanceTypeID)
	ops = append(ops, more...)
	if err != nil {
		return ops, err
	}
	found = map[string]bool{}
	for _, row := range rows {
		found[row.MachineID] = true
	}
	for _, id := range ids {
		if !found[id] {
			return ops, fmt.Errorf("dataset machine %s missing instance type association after readback", id)
		}
	}
	return ops, nil
}
