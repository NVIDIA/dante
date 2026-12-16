// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestChassisLocationUsesEquipmentTrayIndex(t *testing.T) {
	for _, source := range []string{`{"tray_index":0}`, `{"tray_index":8}`} {
		var inventory switchInventory
		if err := json.Unmarshal([]byte(source), &inventory); err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		if !inventory.chassisLocation(response, httptest.NewRequest("GET", "/nvue_v1/platform/chassis-location", nil)) {
			t.Fatal("RMS chassis location request was not handled")
		}
		var got map[string]string
		if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		index, err := strconv.ParseUint(got["tray-index"], 10, 32)
		if err != nil || uint32(index) != *inventory.TrayIndex {
			t.Fatalf("tray index: got %v, want %d", got, *inventory.TrayIndex)
		}
	}
	response := httptest.NewRecorder()
	if (switchInventory{}).chassisLocation(response, httptest.NewRequest("GET", "/nvue_v1/platform/chassis-location", nil)) {
		t.Fatal("missing equipment topology must not invent a tray index")
	}
}
