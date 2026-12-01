// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestScoutModelUncertainStartObservesRunningStateBeforeRecovery(t *testing.T) {
	running, starts := false, 0
	client := Client{HTTP: &http.Client{Transport: scoutTransport(func(req *http.Request) (*http.Response, error) {
		var data any
		switch req.URL.Path {
		case "/api/v1/simulators":
			data = map[string]any{"simulators": []any{map[string]any{"label": "dpu-1", "equipment_type": "bluefield-dpu", "running": running}}}
		case "/api/v1/simulators/dpu-1/start":
			starts++
			running = true
			return nil, io.ErrUnexpectedEOF
		case "/api/v1/simulators/dpu-1":
			data = map[string]any{"label": "dpu-1", "equipment_type": "bluefield-dpu", "running": running, "connections": []any{map[string]any{"protocol": "Redfish", "address": "127.0.0.1", "port": 10001, "state": "listening"}}}
		default:
			t.Fatalf("unexpected model API: %s", req.URL.Path)
		}
		body, _ := json.Marshal(map[string]any{"success": true, "data": data})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}}, nil
	})}}
	equipment := []any{map[string]any{"label": "dpu-1", "type": "bluefield-dpu", "forge_agent": map[string]any{"role": "dpu"}}}
	if err := client.startScoutModels(context.Background(), "http://scout", equipment); err == nil {
		t.Fatal("uncertain model start accepted without observation")
	}
	if starts != 1 {
		t.Fatal("uncertain start was automatically retried")
	}
	if err := client.startScoutModels(context.Background(), "http://scout", equipment); err != nil || starts != 1 {
		t.Fatalf("observed running model was restarted: starts=%d error=%v", starts, err)
	}
}

func TestScoutModelRejectsConflictingInventoryBeforeStartingAnything(t *testing.T) {
	for _, item := range []map[string]any{
		{"label": "dpu-1", "equipment_type": "load-simulator", "running": false},
		{"label": "dpu-1", "equipment_type": "bluefield-dpu"},
		{"label": "other-dpu", "equipment_type": "bluefield-dpu", "running": false},
	} {
		client := Client{HTTP: &http.Client{Transport: scoutTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodGet || req.URL.Path != "/api/v1/simulators" {
				t.Fatal("conflicting inventory caused a mutation")
			}
			body, _ := json.Marshal(map[string]any{"success": true, "data": map[string]any{"simulators": []any{item}}})
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}}, nil
		})}}
		equipment := []any{map[string]any{"label": "dpu-1", "type": "bluefield-dpu", "forge_agent": map[string]any{"role": "dpu"}}}
		if err := client.startScoutModels(context.Background(), "http://scout", equipment); err == nil {
			t.Fatal("conflicting model inventory accepted")
		}
	}
}
