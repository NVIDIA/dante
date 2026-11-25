// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/managed_vm"
)

func TestPowerEndpointGuardsAndRecordsResult(t *testing.T) {
	enabled := true
	done := make(chan struct{})
	h := &managedVMHandler{config: managed_vm.Config{PowerEnabled: &enabled, JobsDirectory: t.TempDir()}, token: "token", runPower: func(ctx context.Context, c managed_vm.Config, r managed_vm.PowerRequest) error {
		if r.MachineID != "existing-id" || r.Name != "restored-host" || r.Action != "pause" {
			t.Error(r)
		}
		<-done
		return nil
	}}
	call := func(body, origin, token string) int {
		r := httptest.NewRequest("POST", "http://dante.test/api/managed-vms/actions", strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Dante-VM-Token", token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.servePower(w, r)
		return w.Code
	}
	body := `{"machineId":"existing-id","name":"restored-host","action":"pause"}`
	for _, request := range []struct {
		body, origin, token string
		status              int
	}{
		{body, "http://evil.test", "token", 403}, {body, "https://dante.test", "token", 403},
		{body, "http://dante.test", "wrong", 403}, {body + ` {}`, "http://dante.test", "token", 400},
		{`{"machineId":"existing-id","name":"restored-host","action":"kill"}`, "http://dante.test", "token", 400},
		{body, "http://dante.test", "token", 202}, {body, "http://dante.test", "token", 409},
	} {
		if got := call(request.body, request.origin, request.token); got != request.status {
			t.Errorf("got %d want %d", got, request.status)
		}
	}
	close(done)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		h.mu.Lock()
		complete := h.powerOperations["existing-id"].Status == "complete"
		h.mu.Unlock()
		if complete {
			reloaded := &managedVMHandler{config: h.config}
			reloaded.loadPowerOperations()
			if reloaded.powerOperations["existing-id"].Status != "complete" {
				t.Fatal("power result was not persisted")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "http://dante.test/api/managed-vms", nil))
			var snapshot map[string]any
			if json.Unmarshal(w.Body.Bytes(), &snapshot) != nil || snapshot["powerEnabled"] != true {
				t.Fatal(w.Body.String())
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("power result did not complete")
}
