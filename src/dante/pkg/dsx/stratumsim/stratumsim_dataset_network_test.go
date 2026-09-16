// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
	"gotest.tools/v3/assert"
)

func TestDatasetPrefixSizing(t *testing.T) {
	for _, tc := range []struct {
		cidr  string
		hosts int
		want  string
	}{
		{"198.18.0.0/24", 18, "198.18.0.0/24"},
		{"198.18.0.0/24", 1476, "198.18.0.0/21"},
		{"10.250.0.0/24", 1476, "10.250.0.0/21"},
		{"198.18.1.0/24", 1476, ""},
		{"198.18.0.0/24", 4090, ""},
		{"198.18.0.1/24", 18, ""},
	} {
		got, err := SizeStratumSIMDatasetPrefix(tc.cidr, tc.hosts)
		if tc.want == "" {
			assert.Assert(t, err != nil)
		} else {
			assert.NilError(t, err)
			assert.Equal(t, got, tc.want)
		}
	}
}

func TestDatasetNativeNetworkPreservesSourceAndScopesBootInterfaces(t *testing.T) {
	manifest, err := ParseStratumSIMDataset([]byte(strings.ReplaceAll(datasetTestYAML, "test-compute-tray", "vera-rubin-compute-tray")))
	assert.NilError(t, err)
	source := string(manifest.Payload)
	network := nativeTestRequest()
	network.NetworkName = "dataset-hosts"
	model := &dataset.Model{Devices: []dataset.Device{{Label: "host-a", Type: "vera-rubin-compute-tray", Role: "host", HostMAC: "02:00:00:01:00:01", SystemUUID: network.SystemUUID, RedfishPort: 10001}}}
	req := StratumSIMDatasetNetworkRequest{Network: network, Manifest: manifest, Model: model}
	raw, marker, err := stratumSIMDatasetNetworkPayload(req, "10.1.0.2")
	assert.NilError(t, err)
	assert.Equal(t, string(manifest.Payload), source)
	var original, derived map[string]any
	assert.NilError(t, json.Unmarshal(manifest.Payload, &original))
	assert.NilError(t, json.Unmarshal(raw, &derived))
	before, after := original["equipment"].([]any), derived["equipment"].([]any)
	assert.Equal(t, len(before), len(after))
	for i, item := range after {
		entry := item.(map[string]any)
		if entry["label"] == "host-a" {
			boot := entry["management_interfaces"].([]any)[0].(map[string]any)
			assert.Equal(t, boot["mac"], model.Devices[0].HostMAC)
			assert.Equal(t, boot["pxe"].(map[string]any)["buildarch"], "arm64")
			assert.Equal(t, boot["network"], "dataset-hosts")
			delete(entry, "management_interfaces")
		}
		assert.DeepEqual(t, entry, before[i])
	}
	assert.Assert(t, strings.HasSuffix(derived["metadata"].(map[string]any)["description"].(string), "\n"+stratumSIMDatasetMarker(*manifest)))
	model.Devices[0].RedfishPort = 11000
	_, nextMarker, err := stratumSIMDatasetNetworkPayload(req, "10.1.0.2")
	assert.NilError(t, err)
	assert.Equal(t, nextMarker, marker)
	model.Devices[0].SystemUUID = "invalid"
	_, _, err = stratumSIMDatasetNetworkPayload(req, "10.1.0.2")
	assert.Assert(t, err != nil)
}
