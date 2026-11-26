// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
	"gotest.tools/v3/assert"
)

func TestDatasetUIUsesIndependentMachinesAndPreservesH100Defaults(t *testing.T) {
	spec := NICoUIDataSpec{SiteID: "site", MachineID: "machine-a", ResourcePrefix: "pilot", IPBlockPrefix: "10.251.0.0", IPBlockPrefixLength: 24, SubnetPrefixLength: 27}
	assert.NilError(t, normalizeNICoUIDataSpec(&spec))
	assert.Equal(t, spec.HardwareName, "dgx-h100")
	assert.DeepEqual(t, nicoUIDataMachines(spec), map[string]string{"pilot-instance": "machine-a"})
	spec.Machines = map[string]string{"tray-a": "machine-a", "tray-b": "machine-b"}
	spec.HardwareName = "vera-rubin-compute-tray"
	assert.NilError(t, normalizeNICoUIDataSpec(&spec))
	assert.DeepEqual(t, nicoUIDataMachines(spec), map[string]string{"pilot-tray-a-instance": "machine-a", "pilot-tray-b-instance": "machine-b"})
	spec.Machines["tray-b"] = "machine-a"
	assert.ErrorContains(t, normalizeNICoUIDataSpec(&spec), "unique")
	spec.Machines = map[string]string{"tray-b": "machine-b"}
	assert.ErrorContains(t, normalizeNICoUIDataSpec(&spec), "primary")
}

func TestDatasetUIRequiresActualComponentLinks(t *testing.T) {
	id := "managed-a"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, r.URL.Query().Get("siteId"), "site")
		writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "rack-id", "name": "rack-a", "components": []any{map[string]any{
			"name": "tray-a", "id": id, "type": "Compute", "serialNumber": "serial-a", "bmcs": []any{map[string]any{"macAddress": "02:00:00:00:00:0a", "ipAddress": "198.19.1.1"}},
		}}}})
	}))
	defer server.Close()
	s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "test", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test"}})
	model := &dataset.Model{Devices: []dataset.Device{{Label: "tray-a", Rack: "rack-a", Role: "host", ExpectedSerial: "serial-a", BMCMAC: "02:00:00:00:00:0A", BMCAddress: "198.19.1.1"}}}
	links := []dataset.DeviceLink{{Label: "tray-a", Role: "host", ExpectedID: "expected-a", DeviceID: "managed-a"}}
	assert.NilError(t, s.VerifyStratumSIMDatasetUITopology(context.Background(), "site", model, links))
	id = "foreign"
	assert.ErrorContains(t, s.VerifyStratumSIMDatasetUITopology(context.Background(), "site", model, links), "differs")
	links[0].Provisional = true
	assert.ErrorContains(t, s.VerifyStratumSIMDatasetUITopology(context.Background(), "site", model, links), "managed")
}

func TestDatasetUITopologyPaginationAndSchema(t *testing.T) {
	for _, mode := range []string{"id", "componentId", "repeated", "envelope", "conflict", "missing-id", "missing-component"} {
		t.Run(mode, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				assert.Equal(t, r.URL.Query().Get("siteId"), "site")
				assert.Equal(t, r.URL.Query().Get("includeComponents"), "true")
				assert.Equal(t, r.URL.Query().Get("pageSize"), "5")
				assert.Equal(t, r.URL.Query().Get("pageNumber"), fmt.Sprint(requests))
				if mode == "envelope" {
					_, _ = w.Write([]byte(`{"message":"Complete result exceeds size limit.","data":null}[]`))
					return
				}
				if requests == 1 || mode == "repeated" {
					items := []any{}
					for i := 0; i < 5; i++ {
						items = append(items, map[string]any{"id": fmt.Sprint(i), "name": fmt.Sprint(i)})
					}
					writeLifecycleJSON(t, w, http.StatusOK, items)
					return
				}
				component := map[string]any{"name": "tray", "id": "host", "type": "Compute", "serialNumber": "serial", "bmcs": []any{map[string]any{"macAddress": "mac", "ipAddress": "ip"}}}
				if mode == "componentId" {
					delete(component, "id")
					component["componentId"] = "host"
				}
				if mode == "conflict" {
					component["componentId"] = "foreign"
				}
				if mode == "missing-id" {
					delete(component, "id")
				}
				if mode == "missing-component" {
					writeLifecycleJSON(t, w, http.StatusOK, []any{})
					return
				}
				writeLifecycleJSON(t, w, http.StatusOK, []any{map[string]any{"id": "last-rack", "name": "rack", "components": []any{component}}})
			}))
			defer server.Close()
			s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "test", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test"}})
			model := &dataset.Model{Devices: []dataset.Device{{Label: "tray", Rack: "rack", Role: "host", ExpectedSerial: "serial", BMCMAC: "mac", BMCAddress: "ip"}}}
			err := s.VerifyStratumSIMDatasetUITopology(context.Background(), "site", model, []dataset.DeviceLink{{Label: "tray", DeviceID: "host"}})
			switch mode {
			case "id", "componentId":
				assert.NilError(t, err)
				assert.Equal(t, requests, 2)
			case "repeated":
				assert.ErrorContains(t, err, "repeated rack ID")
			case "envelope":
				assert.ErrorContains(t, err, "Complete result exceeds size limit.")
			case "conflict":
				assert.ErrorContains(t, err, "conflicting")
			case "missing-id":
				assert.ErrorContains(t, err, "no ID")
			case "missing-component":
				assert.Assert(t, IsDatasetUITopologyPending(err))
				return
			}
			assert.Assert(t, !IsDatasetUITopologyPending(err))
		})
	}
}
