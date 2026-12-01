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

// SiteCollectionEmpty scans visible records and selects the site locally. NICo
// rejects site-filtered queries after that registration or tenant access is gone.
// Unrelated records are read only; missing ownership data never counts as empty.
func (s *MachineFlowSession) SiteCollectionEmpty(ctx context.Context, resource, siteID string) (bool, error) {
	if _, err := uuid.Parse(siteID); err != nil {
		return false, fmt.Errorf("valid site UUID required")
	}
	switch resource {
	case "instance", "allocation", "machine", "expected-machine", "expected-switch", "expected-power-shelf", "expected-rack", "instance/type", "vpc", "ipblock":
	default:
		return false, fmt.Errorf("unsupported site collection")
	}
	if s.dryRun {
		return true, nil
	}
	for page := 1; page <= 100; page++ {
		var rows []map[string]any
		query := url.Values{"pageNumber": {fmt.Sprint(page)}, "pageSize": {"100"}}
		_, err := s.doJSON(ctx, "observe-site-collection", http.MethodGet, "/"+resource+"?"+query.Encode(), "/v2/org/{org}/nico/"+resource, nil, []int{http.StatusOK}, &rows)
		if err != nil {
			return false, err
		}
		if rows == nil {
			return false, fmt.Errorf("site collection is not an array")
		}
		for _, row := range rows {
			id, ok := row["siteId"].(string)
			if !ok || id == "" {
				return false, fmt.Errorf("site collection has ambiguous ownership")
			}
			if id == siteID {
				return false, nil
			}
		}
		if len(rows) < 100 {
			return true, nil
		}
	}
	return false, fmt.Errorf("site collection exceeded bounded scan")
}
