// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadEquipmentHardwareBindsSelectedDataset(t *testing.T) {
	workspace := t.TempDir()
	const filename = "equipment.yaml"
	const source = `equipment:
  - label: tray-1
    type: gb200-nvl-switch-tray
    metadata:
      devlab:
        firmware:
          managers:
            bmc: "model-version"
    protocols:
      - type: NVOS
        address: 0.0.0.0
        nvue_port: 25000
        profile_selection:
          nvos_version: "25.02.2553"
          hardware_platform: gb200-nvl-switch-tray
        password: private-fixture
  - label: disabled-tray
    type: gb200-nvl-switch-tray
    enabled: false
`
	if err := os.WriteFile(filepath.Join(workspace, filename), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	dataset, err := ParseDataset([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := ReadEquipmentHardware(workspace, filename, dataset.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	record := snapshot.Equipment[0]
	if !*record.Enabled || *snapshot.Equipment[1].Enabled || record.Protocols[0].ProfileSelection.Version != "25.02.2553" {
		t.Fatalf("unexpected equipment hardware projection: %+v", record)
	}
	if record.Metadata.Devlab.Firmware.Managers["bmc"] != "model-version" {
		t.Fatal("lost declared firmware version")
	}
	data, err := json.Marshal(snapshot)
	if err != nil || strings.Contains(string(data), "private-fixture") {
		t.Fatal("invalid filtered hardware snapshot")
	}
	if _, err := ReadEquipmentHardware(workspace, filename, strings.Repeat("b", 64)); !errors.Is(err, ErrDatasetMismatch) {
		t.Fatalf("unexpected mismatch result: %v", err)
	}
}

func TestReadHardwareUsesSelectedLiveDeployment(t *testing.T) {
	digest := strings.Repeat("a", 64)
	device := map[string]any{"label": "host-1", "enabled": true, "type": "gb200-compute-tray", "protocols": []any{map[string]any{"type": "Redfish", "port": 17001, "password": "private-fixture"}}, "forge_agent": map[string]any{"key": "private-fixture"}}
	device["management_interfaces"] = []any{map[string]any{"id": "host", "link_state": "up", "pxe": map[string]any{"architecture_code": 11}}}
	items := []any{device}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/deployments/current" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"loaded": true, "config": map[string]any{"metadata": map[string]string{"description": "workshop\n" + marker(digest)}, "equipment": items}}}); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	client, err := NewClient(srv.URL, srv.Client(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := client.ReadHardware(context.Background(), digest)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(snapshot)
	if err != nil || len(snapshot.Equipment) != 1 || strings.Contains(string(data), "private-fixture") {
		t.Fatal("invalid filtered hardware snapshot")
	}
	record := snapshot.Equipment[0]
	if record.Protocols[0].Port != 17001 || record.Interfaces[0].LinkState != "up" || record.Interfaces[0].PXE.ArchitectureCode != 11 {
		t.Fatal("lost modeled interface or PXE settings")
	}
	_, err = client.ReadHardware(context.Background(), strings.Repeat("b", 64))
	if !errors.Is(err, ErrDatasetMismatch) {
		t.Fatalf("unexpected mismatch result: %v", err)
	}
	items = append(items, device)
	if _, err = client.ReadHardware(context.Background(), digest); err == nil {
		t.Fatal("accepted duplicate hardware identity")
	}
}
