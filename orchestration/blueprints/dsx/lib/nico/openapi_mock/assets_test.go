// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package openapi_mock

import (
	"encoding/json"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestEmbeddedAssetsCoverGeneratedOperationsAndValidOverrides(t *testing.T) {
	assets, err := LoadAssets()
	assert.NilError(t, err)
	assert.Assert(t, len(assets.IndexHTML) > 0)
	assert.Assert(t, len(assets.PluginJS) > 0)
	assert.Assert(t, len(assets.BootstrapJS) > 0)

	var baseline FixtureDocument
	assert.NilError(t, json.Unmarshal([]byte(assets.FixturesJSON), &baseline))
	assert.Equal(t, baseline.Source.OperationCount, 214)
	assert.Equal(t, len(baseline.Fixtures), baseline.Source.OperationCount)
	assert.Equal(t, len(baseline.ByMethodPath), baseline.Source.OperationCount)
	for methodPath, fixtureKey := range baseline.ByMethodPath {
		assert.Assert(t, baseline.Fixtures[fixtureKey].Status >= 200, methodPath)
		assert.Assert(t, baseline.Fixtures[fixtureKey].Status < 300, methodPath)
	}

	var overrides struct {
		Fixtures map[string]json.RawMessage `json:"fixtures"`
	}
	assert.NilError(t, json.Unmarshal([]byte(assets.OverridesJSON), &overrides))
	for operationID := range overrides.Fixtures {
		_, ok := baseline.Fixtures[operationID]
		assert.Assert(t, ok, "unknown curated operationId %s", operationID)
	}
}

func TestEmbeddedPluginContainsNetworkSafetyBoundary(t *testing.T) {
	assets, err := LoadAssets()
	assert.NilError(t, err)
	assert.Assert(t, containsAll(assets.PluginJS,
		"wrapActions",
		"executeRequest",
		"Mock Mode blocked network request",
		"Bearer mock-token",
		"mock://nico",
	))
	assert.Assert(t, containsAll(assets.IndexHTML,
		"Mock Mode",
		"No request is sent to a NICo API",
		"connect-src 'self'",
	))
}

func containsAll(value string, expected ...string) bool {
	for _, item := range expected {
		if !strings.Contains(value, item) {
			return false
		}
	}
	return true
}
