// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simproxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const simpleUpdate = "/redfish/v1/UpdateService/Actions/UpdateService.SimpleUpdate"
const imageTaskPrefix = "/redfish/v1/TaskService/Tasks/dsx-image-"
const osTarget = firmwareCollection + "/DPU_OS"

// DPF encodes its BFB and device-specific bf.cfg as a single registry path.
// Parse it as data. The simulated BMC never connects to a caller-supplied URL.
var dpfBundlePath = regexp.MustCompile(`^(?:https?://)?[a-zA-Z0-9.-]+(?::[0-9]+)?/bfb/\?\?([a-z0-9.-]+\.bfb),bfcfg/([a-z0-9.-]+)_(node-[a-z0-9-]+)_([a-f0-9-]{36})\?/bfb-to-install$`)

type modeledImageTask struct {
	ID     string
	Bundle string
	UEFI   string `json:",omitempty"`
	BSP    string `json:",omitempty"`
}

func (b *provisioningBMC) serveImageTask(w http.ResponseWriter, r *http.Request, path, user, password string) bool {
	versionKey := ""
	if r.Method == http.MethodGet && (path == firmwareCollection+"/DPU_BSP" || path == firmwareCollection+"/DPU_UEFI") {
		b.mu.Lock()
		if task := b.state.ImageTask; task != nil && task.UEFI != "" && task.BSP != "" {
			versionKey = strings.TrimPrefix(path, firmwareCollection+"/")
		}
		b.mu.Unlock()
	}
	read := r.Method == http.MethodGet && (strings.HasPrefix(path, imageTaskPrefix) || path == osTarget || versionKey != "")
	if !read && (r.Method != http.MethodPost || path != simpleUpdate) {
		return false
	}
	var update struct {
		ImageURI         string
		TransferProtocol string
		Targets          []string
	}
	if !read {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			http.Error(w, "invalid image update request", http.StatusBadRequest)
			return true
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if json.Unmarshal(body, &update) != nil || len(update.Targets) != 1 || strings.TrimPrefix(update.Targets[0], "/") != osTarget[1:] {
			return false // Delegate all other firmware operations to StratumSIM.
		}
	}
	if !b.administrator(r.Context(), user, password) {
		http.Error(w, "BMC administrator authentication required", http.StatusUnauthorized)
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	task := b.state.ImageTask
	if !read {
		parts := dpfBundlePath.FindStringSubmatch(update.ImageURI)
		if update.TransferProtocol != "HTTP" || len(parts) == 0 || !strings.HasSuffix(parts[3], "-device-"+strings.ReplaceAll(strings.ToLower(b.dpuMAC), ":", "-")) {
			http.Error(w, "BFB request does not select this DPU", http.StatusBadRequest)
			return true
		}
		if !b.state.RShimEnabled {
			http.Error(w, "BMC RShim is disabled", http.StatusConflict)
			return true
		}
		id := fmt.Sprintf("dsx-image-%x", sha256.Sum256([]byte(b.state.Serial+"\n"+update.ImageURI)))
		if task == nil || task.ID != id {
			next := b.state
			next.ImageTask = &modeledImageTask{ID: id, Bundle: parts[1]}
			if err := b.commit(next); err != nil {
				http.Error(w, "could not persist simulated DPU image", http.StatusInternalServerError)
				return true
			}
			task = next.ImageTask
		}
	}
	if task == nil || (read && versionKey == "" && path != osTarget && path != "/redfish/v1/TaskService/Tasks/"+task.ID) {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	if versionKey != "" {
		version := task.UEFI
		if versionKey == "DPU_BSP" {
			version = task.BSP
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"@odata.id": path, "@odata.type": "#SoftwareInventory.v1_4_0.SoftwareInventory",
			"Id": versionKey, "Name": versionKey, "Version": version, "Description": "DSX OS Sim installed bundle",
		})
		return true
	}
	if path == osTarget {
		_ = json.NewEncoder(w).Encode(map[string]any{"@odata.id": osTarget, "Id": "DPU_OS", "Name": "Simulated BlueField OS", "Version": task.Bundle, "Updateable": true})
		return true
	}
	location := "/redfish/v1/TaskService/Tasks/" + task.ID
	if !read {
		w.Header().Set("Location", location)
		w.WriteHeader(http.StatusAccepted)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"@odata.id": location, "Id": task.ID, "Name": "DSX OS Sim modeled image install", "TaskState": "Completed", "TaskStatus": "OK", "PercentComplete": 100, "Oem": map[string]any{"DSXOSSim": map[string]any{"Simulated": true, "Bundle": task.Bundle}}})
	return true
}

type modeledBootKey struct{}

// Preserve native power and boot evidence. Project simulated startup only when
// the co-located DPU runtime acknowledges this device's current image task.
func (b *provisioningBMC) projectBoot(ctx context.Context, doc map[string]any) bool {
	if doc["Id"] != "Bluefield" || doc["PowerState"] != "On" {
		return false
	}
	progress, _ := doc["BootProgress"].(map[string]any)
	if existing, _ := progress["OemLastState"].(string); existing != "" {
		return false
	}
	b.mu.Lock()
	task, serial := b.state.ImageTask, b.state.Serial
	b.mu.Unlock()
	if task == nil {
		return false
	}
	input, _ := json.Marshal(map[string]string{"task": task.ID, "serial": serial})
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:8093/simulated-boot", bytes.NewReader(input))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var ack struct {
		Task, Serial, UEFI, BSP string
		Machine                 string `json:"machine_id"`
		Started                 time.Time
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&ack) != nil || ack.Task != task.ID || ack.Serial != serial || ack.Machine == "" || ack.Started.IsZero() {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state.ImageTask != task {
		return false
	}
	if ack.UEFI != "" && ack.BSP != "" && (task.UEFI != ack.UEFI || task.BSP != ack.BSP) {
		next := b.state
		installed := *task
		installed.UEFI, installed.BSP = ack.UEFI, ack.BSP
		next.ImageTask = &installed
		if b.commit(next) != nil {
			return false
		}
	}
	if progress == nil {
		progress = map[string]any{}
		doc["BootProgress"] = progress
	}
	progress["OemLastState"] = "OsIsRunning"
	progress["LastStateTime"] = ack.Started
	return true
}
