// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/managed_vm"
)

type managedVMHandler struct {
	config          managed_vm.Config
	mu              sync.Mutex
	active          bool
	token           string
	run             func(context.Context, managed_vm.Config, managed_vm.Job)
	inventoryMu     sync.Mutex
	inventoryAt     time.Time
	inventoryCache  managed_vm.Inventory
	inventoryErr    error
	readInventory   func(context.Context, managed_vm.Config) (managed_vm.Inventory, error)
	powerOperations map[string]managedVMPowerOperation
	runPower        func(context.Context, managed_vm.Config, managed_vm.PowerRequest) error
}

func registerManagedVMs(m *http.ServeMux, conf Config) error {
	c := conf.ManagedVMs
	if c.Enabled == nil || !*c.Enabled {
		m.HandleFunc("/api/managed-vms", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"enabled": false, "jobs": []any{}})
		})
		return nil
	}
	ui := NormalizeNICoUIConfig(conf.NICoUI)
	if ui.DevelopmentAuth.Enabled == nil || !*ui.DevelopmentAuth.Enabled || ui.DataMode != "live" {
		return fmt.Errorf("managed VMs require NICo live development authentication")
	}
	if err := managed_vm.ValidateConfig(c); err != nil {
		return err
	}
	c.RESTURL = fmt.Sprintf("http://127.0.0.1:%d%sv2/org/%s/nico", conf.Port, ui.NICoAPIBasePath, url.PathEscape(ui.Organization))
	if err := os.MkdirAll(c.JobsDirectory, 0700); err != nil {
		return err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	h := &managedVMHandler{config: c, token: hex.EncodeToString(key), run: managed_vm.Run}
	// Interrupted work remains visible after restart and is never silently replayed.
	for _, j := range h.jobs() {
		if j.Status == "running" {
			j.Status = "failed"
			j.Stage = "Interrupted"
			j.Message = "DANTE restarted during this job. Inspect the existing VM group before creating another."
			_ = managed_vm.Save(filepath.Join(c.JobsDirectory, j.ID), j)
		}
	}
	m.Handle("/api/managed-vms", h)
	m.HandleFunc("/api/managed-vms/inventory", h.serveInventory)
	h.loadPowerOperations()
	m.HandleFunc("/api/managed-vms/actions", h.servePower)
	return nil
}

func (h *managedVMHandler) serveInventory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	h.inventoryMu.Lock()
	if h.inventoryAt.IsZero() || time.Since(h.inventoryAt) >= 10*time.Second {
		read := h.readInventory
		if read == nil {
			read = managed_vm.ReadInventory
		}
		h.inventoryCache, h.inventoryErr = read(r.Context(), h.config)
		h.inventoryAt = time.Now()
	}
	result, err := h.inventoryCache, h.inventoryErr
	// Decorate a copy: creation history must never become the inventory source.
	result.Machines = append([]managed_vm.VirtualMachine{}, result.Machines...)
	h.inventoryMu.Unlock()
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	jobs := h.jobs()
	for i := range result.Machines {
		m := &result.Machines[i]
		for _, j := range jobs {
			if j.HostName == m.Name && j.Stack == m.Stack {
				m.JobID, m.DisplayName = j.ID, j.Name
				break
			}
		}
	}
	_ = json.NewEncoder(w).Encode(result)
}
func (h *managedVMHandler) jobs() []managed_vm.Job {
	entries, _ := os.ReadDir(h.config.JobsDirectory)
	jobs := []managed_vm.Job{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(h.config.JobsDirectory, e.Name(), "status.json"))
		if err != nil {
			continue
		}
		var j managed_vm.Job
		if json.Unmarshal(b, &j) == nil {
			jobs = append(jobs, j)
		}
	}
	sort.Slice(jobs, func(a, b int) bool { return jobs[a].CreatedAt > jobs[b].CreatedAt })
	return jobs
}
func (h *managedVMHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		h.mu.Lock()
		active := h.active
		operations := make([]managedVMPowerOperation, 0, len(h.powerOperations))
		for _, operation := range h.powerOperations {
			operations = append(operations, operation)
		}
		h.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"enabled": true, "creationEnabled": !(h.config.InventoryOnly != nil && *h.config.InventoryOnly), "powerEnabled": h.config.PowerEnabled != nil && *h.config.PowerEnabled, "powerOperations": operations, "active": active, "csrfToken": h.token, "jobs": h.jobs()})
		return
	}
	if h.config.InventoryOnly != nil && *h.config.InventoryOnly {
		w.Header().Set("Allow", "GET")
		http.Error(w, "VM creation is disabled for this workspace's fixed topology", http.StatusMethodNotAllowed)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !terminalOrigin(r) || r.Header.Get("X-Dante-VM-Token") != h.token || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "same-origin request required", http.StatusForbidden)
		return
	}
	var req managed_vm.Request
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		http.Error(w, "invalid VM request", http.StatusBadRequest)
		return
	}
	if err := managed_vm.ValidateRequest(req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active {
		http.Error(w, "a VM creation job is already running", http.StatusConflict)
		return
	}
	for _, operation := range h.powerOperations {
		if operation.Status == "running" {
			http.Error(w, "wait for the current VM power operation before creating a VM", http.StatusConflict)
			return
		}
	}
	if retryID := r.URL.Query().Get("retry"); retryID != "" {
		for _, prior := range h.jobs() {
			if prior.ID != retryID {
				continue
			}
			if prior.Status != "failed" || (prior.RegistrationAttempted && prior.ExpectedMachineID == "") {
				http.Error(w, "This job cannot be resumed automatically; inspect its NICo registration", http.StatusConflict)
				return
			}
			prior.Status = "running"
			prior.Stage = "Queued"
			prior.Message = "Resuming setup of the same VM group."
			if prior.ExpectedMachineID != "" {
				prior.Message = "Resuming observation of the existing registration. No VM or registration action will be replayed."
			}
			prior.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			if err := managed_vm.Save(filepath.Join(h.config.JobsDirectory, prior.ID), prior); err != nil {
				http.Error(w, "could not save resumed job", http.StatusInternalServerError)
				return
			}
			h.start(prior)
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(prior)
			return
		}
		http.Error(w, "job not found", http.StatusNotFound)
		return
	}
	for _, j := range h.jobs() {
		if strings.EqualFold(j.Name, req.Name) && (j.Status != "failed" || j.HostName != "") {
			http.Error(w, "that VM name is already recorded; choose a new name", http.StatusConflict)
			return
		}
	}
	id := make([]byte, 12)
	if _, err := rand.Read(id); err != nil {
		http.Error(w, "could not reserve job", http.StatusInternalServerError)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	j := managed_vm.Job{Request: req, ID: hex.EncodeToString(id), Status: "running", Stage: "Queued", Message: "Preparing a new managed VM group.", CreatedAt: now, UpdatedAt: now}
	dir := filepath.Join(h.config.JobsDirectory, j.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		http.Error(w, "could not reserve job directory", http.StatusInternalServerError)
		return
	}
	if err := managed_vm.Save(dir, j); err != nil {
		http.Error(w, "could not save job", http.StatusInternalServerError)
		return
	}
	h.start(j)
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(j)
}

func (h *managedVMHandler) start(j managed_vm.Job) {
	h.active = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
		defer cancel()
		h.run(ctx, h.config, j)
		h.mu.Lock()
		h.active = false
		h.mu.Unlock()
	}()
}
