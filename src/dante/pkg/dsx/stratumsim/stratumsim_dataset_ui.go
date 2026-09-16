// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
)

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
	var racks []struct {
		Name       string `json:"name"`
		Components []struct {
			Name   string `json:"name"`
			ID     string `json:"componentId"`
			Type   string `json:"type"`
			Serial string `json:"serialNumber"`
			BMCs   []struct {
				MAC string `json:"macAddress"`
				IP  string `json:"ipAddress"`
			} `json:"bmcs"`
		} `json:"components"`
	}
	_, err := s.doJSON(ctx, "verify-dataset-rack-components", http.MethodGet, "/rack?siteId="+url.QueryEscape(siteID)+"&includeComponents=true&pageSize=100", "/v2/org/{org}/nico/rack", nil, []int{http.StatusOK}, &racks)
	if err != nil {
		return err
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
					return fmt.Errorf("NICo UI component identity differs for %s", device.Label)
				}
				bmc := false
				for _, candidate := range component.BMCs {
					if strings.EqualFold(candidate.MAC, device.BMCMAC) && candidate.IP == device.BMCAddress {
						bmc = true
					}
				}
				if !bmc {
					return fmt.Errorf("NICo UI component BMC differs for %s", device.Label)
				}
				matches++
			}
		}
		if matches != 1 {
			return fmt.Errorf("NICo UI has %d exact rack components for %s", matches, device.Label)
		}
	}
	return nil
}
