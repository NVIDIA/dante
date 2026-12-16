// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"encoding/json"
	"net/http"
	"strconv"
)

type switchInventory struct {
	RackSerial string  `json:"rack_serial"`
	Serial     string  `json:"serial"`
	TrayIndex  *uint32 `json:"tray_index"`
}

// RMS selects the primary switch using its index in the selected rack inventory.
func (i switchInventory) chassisLocation(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/nvue_v1/platform/chassis-location" || i.TrayIndex == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodGet {
		data := object{"tray-index": strconv.FormatUint(uint64(*i.TrayIndex), 10)}
		if i.RackSerial != "" {
			data["chassis-sn"] = i.RackSerial
			data["slot-number"] = strconv.FormatUint(uint64(*i.TrayIndex)+19, 10)
			data["topology-id"] = "128"
		}
		json.NewEncoder(w).Encode(data)
	}
	return true
}
