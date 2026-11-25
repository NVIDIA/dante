// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package openapi_mock

import (
	"embed"
	"fmt"
)

// AssetBundle contains the static files mounted into the existing Swagger UI
// container. Keeping the baseline and curated overrides separate makes fixture
// changes reviewable without expanding handwritten JavaScript.
type AssetBundle struct {
	IndexHTML     string
	PluginJS      string
	BootstrapJS   string
	FixturesJSON  string
	OverridesJSON string
}

//go:embed assets/index.html assets/mock-plugin.js assets/mock-bootstrap.js assets/mock-fixtures.json assets/mock-overrides.json
var embeddedAssets embed.FS

// LoadAssets returns the browser assets compiled into the Dante binary.
func LoadAssets() (AssetBundle, error) {
	read := func(name string) (string, error) {
		value, err := embeddedAssets.ReadFile("assets/" + name)
		if err != nil {
			return "", fmt.Errorf("read embedded NICo OpenAPI mock asset %s: %w", name, err)
		}
		return string(value), nil
	}

	var result AssetBundle
	var err error
	if result.IndexHTML, err = read("index.html"); err != nil {
		return AssetBundle{}, err
	}
	if result.PluginJS, err = read("mock-plugin.js"); err != nil {
		return AssetBundle{}, err
	}
	if result.BootstrapJS, err = read("mock-bootstrap.js"); err != nil {
		return AssetBundle{}, err
	}
	if result.FixturesJSON, err = read("mock-fixtures.json"); err != nil {
		return AssetBundle{}, err
	}
	if result.OverridesJSON, err = read("mock-overrides.json"); err != nil {
		return AssetBundle{}, err
	}
	return result, nil
}
