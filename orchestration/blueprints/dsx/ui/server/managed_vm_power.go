// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/managed_vm"
)

type managedVMPowerOperation struct {
	managed_vm.PowerRequest
	Status    string `json:"status"`
	Message   string `json:"message"`
	UpdatedAt string `json:"updatedAt"`
}

func (h *managedVMHandler) loadPowerOperations() {
	h.powerOperations = map[string]managedVMPowerOperation{}
	b, err := os.ReadFile(filepath.Join(h.config.JobsDirectory, "power-operations.json"))
	if err == nil {
		_ = json.Unmarshal(b, &h.powerOperations)
	}
	if h.powerOperations == nil {
		h.powerOperations = map[string]managedVMPowerOperation{}
	}
	for id, operation := range h.powerOperations {
		if operation.Status == "running" {
			operation.Status = "failed"
			operation.Message = "DANTE restarted during this operation. Inspect the current VM state before retrying."
			h.powerOperations[id] = operation
		}
	}
}

func (h *managedVMHandler) savePowerOperations() error {
	b, err := json.Marshal(h.powerOperations)
	if err != nil {
		return err
	}
	path := filepath.Join(h.config.JobsDirectory, "power-operations.json")
	if err := os.WriteFile(path+".tmp", b, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (h *managedVMHandler) servePower(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.config.PowerEnabled == nil || !*h.config.PowerEnabled {
		http.Error(w, "VM power controls are disabled in this workspace", http.StatusMethodNotAllowed)
		return
	}
	if !terminalOrigin(r) || r.Header.Get("X-Dante-VM-Token") != h.token || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "same-origin request required", http.StatusForbidden)
		return
	}
	var request managed_vm.PowerRequest
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&request) != nil || d.Decode(&struct{}{}) != io.EOF || request.MachineID == "" || request.Name == "" {
		http.Error(w, "invalid VM power request", http.StatusBadRequest)
		return
	}
	switch request.Action {
	case "start", "stop", "restart", "pause", "resume":
	default:
		http.Error(w, "unsupported VM power action", http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	if h.active {
		h.mu.Unlock()
		http.Error(w, "wait for VM creation to finish before changing power", http.StatusConflict)
		return
	}
	if h.powerOperations == nil {
		h.powerOperations = map[string]managedVMPowerOperation{}
	}
	if prior, ok := h.powerOperations[request.MachineID]; ok && prior.Status == "running" {
		h.mu.Unlock()
		http.Error(w, "a power operation is already running for this VM", http.StatusConflict)
		return
	}
	operation := managedVMPowerOperation{PowerRequest: request, Status: "running", Message: "Waiting for the VM runtime.", UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	prior, hadPrior := h.powerOperations[request.MachineID]
	h.powerOperations[request.MachineID] = operation
	if err := h.savePowerOperations(); err != nil {
		if hadPrior {
			h.powerOperations[request.MachineID] = prior
		} else {
			delete(h.powerOperations, request.MachineID)
		}
		h.mu.Unlock()
		http.Error(w, "could not record the VM power operation", http.StatusInternalServerError)
		return
	}
	h.mu.Unlock()
	go func(operation managedVMPowerOperation) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		run := h.runPower
		if run == nil {
			run = managed_vm.Power
		}
		err := run(ctx, h.config, request)
		operation.Status, operation.Message = "complete", "VM runtime completed the action."
		if err != nil {
			operation.Status, operation.Message = "failed", err.Error()
		}
		operation.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		h.mu.Lock()
		h.powerOperations[request.MachineID] = operation
		_ = h.savePowerOperations()
		h.mu.Unlock()
		h.inventoryMu.Lock()
		h.inventoryAt = time.Time{}
		h.inventoryMu.Unlock()
	}(operation)
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(operation)
}
