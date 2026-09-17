// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
)

// DatasetUITopologyPendingError describes inventory that has not converged yet.
// Transport/schema errors must not be mistaken for pending inventory.
type DatasetUITopologyPendingError struct{ detail string }

func (e *DatasetUITopologyPendingError) Error() string { return e.detail }

func IsDatasetUITopologyPending(err error) bool {
	var pending *DatasetUITopologyPendingError
	return errors.As(err, &pending)
}

// VerifyStratumSIMDatasetUITopology reads the actual rack/component projection.
// Inventory linkage is not a claim of RMS, switch or shelf operational readiness.
func (s *MachineFlowSession) VerifyStratumSIMDatasetUITopology(ctx context.Context, siteID string, model *dataset.Model, links []dataset.DeviceLink) error {
	if siteID == "" || model == nil || len(model.Devices) == 0 || len(links) != len(model.Devices) {
		return fmt.Errorf("dataset UI verification requires exact site, model and device links")
	}
	expected := map[string]dataset.DeviceLink{}
	for _, link := range links {
		if link.DeviceID == "" || link.Provisional || expected[link.Label].DeviceID != "" {
			return fmt.Errorf("dataset UI requires unique managed component links")
		}
		expected[link.Label] = link
	}
	if s.dryRun {
		return nil
	}
	type rackRecord struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Components []struct {
			Name     string `json:"name"`
			ID       string `json:"id"`
			LegacyID string `json:"componentId"`
			Type     string `json:"type"`
			Serial   string `json:"serialNumber"`
			BMCs     []struct {
				MAC string `json:"macAddress"`
				IP  string `json:"ipAddress"`
			} `json:"bmcs"`
		} `json:"components"`
	}
	// Component-rich racks can exceed Flow's response limit at 100 per page.
	const pageSize = 5
	var racks []rackRecord
	seen := map[string]bool{}
	for page := 1; ; page++ {
		if page > 1000 {
			return fmt.Errorf("dataset UI rack collection exceeded the pagination bound")
		}
		path := fmt.Sprintf("/rack?siteId=%s&includeComponents=true&pageSize=%d&pageNumber=%d", url.QueryEscape(siteID), pageSize, page)
		var raw json.RawMessage
		_, err := s.doJSON(ctx, "verify-dataset-rack-components", http.MethodGet, path, "/v2/org/{org}/nico/rack", nil, []int{http.StatusOK}, &raw)
		if err != nil {
			return err
		}
		if len(raw) == 0 || raw[0] != '[' {
			var failure struct {
				Message string `json:"message"`
			}
			_ = json.Unmarshal(raw, &failure)
			return fmt.Errorf("dataset UI rack page %d returned a non-array response (HTTP 200): %s", page, failure.Message)
		}
		var items []rackRecord
		if err := json.Unmarshal(raw, &items); err != nil {
			return fmt.Errorf("decode dataset UI rack page %d: %w", page, err)
		}
		for i := range items {
			rack := &items[i]
			if rack.ID == "" || seen[rack.ID] {
				return fmt.Errorf("dataset UI rack page %d contains missing or repeated rack ID", page)
			}
			seen[rack.ID] = true
			for j := range rack.Components {
				component := &rack.Components[j]
				if component.ID != "" && component.LegacyID != "" && component.ID != component.LegacyID {
					return fmt.Errorf("dataset UI component %s has conflicting id and componentId", component.Name)
				}
				if component.ID == "" {
					component.ID = component.LegacyID
				}
				if component.ID == "" {
					return fmt.Errorf("dataset UI component %s has no ID", component.Name)
				}
			}
		}
		racks = append(racks, items...)
		if len(items) < pageSize {
			break
		}
	}
	for _, device := range model.Devices {
		matches := 0
		for _, rack := range racks {
			if rack.Name != device.Rack {
				continue
			}
			for _, component := range rack.Components {
				if component.Name != device.Label {
					continue
				}
				if component.ID != expected[device.Label].DeviceID || component.Type != map[string]string{"host": "Compute", "switch": "NVSwitch", "power_shelf": "PowerShelf"}[device.Role] || component.Serial != device.ExpectedSerial {
					return &DatasetUITopologyPendingError{fmt.Sprintf("NICo UI component identity differs for %s", device.Label)}
				}
				bmc := false
				for _, candidate := range component.BMCs {
					if strings.EqualFold(candidate.MAC, device.BMCMAC) && candidate.IP == device.BMCAddress {
						bmc = true
					}
				}
				if !bmc {
					return &DatasetUITopologyPendingError{fmt.Sprintf("NICo UI component BMC differs for %s", device.Label)}
				}
				matches++
			}
		}
		if matches != 1 {
			return &DatasetUITopologyPendingError{fmt.Sprintf("NICo UI has %d exact rack components for %s", matches, device.Label)}
		}
	}
	return nil
}
