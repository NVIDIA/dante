// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package api

import (
	"encoding/json"
	"fmt"
)

// ForRedfishProxy keeps the source inventory identity and returns a private
// runtime payload. Upstream e63 accepts host/DPU serial overrides, but rejects
// switch/shelf overrides. Those exact authored serials are served by the proxy.
// The source dataset and all management interfaces/protocols remain unchanged.
func (d *Dataset) ForRedfishProxy() (*Dataset, error) {
	if !d.valid() {
		return nil, fmt.Errorf("parsed source dataset required")
	}
	var doc map[string]any
	if e := json.Unmarshal(d.payload, &doc); e != nil {
		return nil, e
	}
	for _, raw := range doc["equipment"].([]any) {
		item := raw.(map[string]any)
		if item["type"] == "gb200-nvl-switch-tray" || item["type"] == "gb200-power-shelf-33kw" {
			delete(item, "hardware_identity")
		}
	}
	payload, e := json.Marshal(doc)
	if e != nil {
		return nil, e
	}
	copy := *d
	copy.payload = payload
	return &copy, nil
}
