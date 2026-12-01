// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"regexp"
	"time"
)

var imageTaskID = regexp.MustCompile(`^dsx-image-[0-9a-f]{64}$`)

type simulatedBoot struct {
	Task    string    `json:"task"`
	Serial  string    `json:"serial"`
	Machine string    `json:"machine_id"`
	Started time.Time `json:"started"`
	UEFI    string    `json:"uefi,omitempty"`
	BSP     string    `json:"bsp,omitempty"`
}

// The BMC selects the installed image. The DPU worker starts that model only
// for its enrolled machine and a running device in its admitted hardware fleet.
func (r *Runtime) boot(w http.ResponseWriter, q *http.Request) {
	ip, _, _ := net.SplitHostPort(q.RemoteAddr)
	if !net.ParseIP(ip).IsLoopback() {
		http.Error(w, "pod-local operation", http.StatusForbidden)
		return
	}
	var input struct{ Task, Serial string }
	if json.NewDecoder(http.MaxBytesReader(w, q.Body, 1024)).Decode(&input) != nil || !imageTaskID.MatchString(input.Task) || input.Serial == "" {
		http.Error(w, "invalid simulated boot request", 400)
		return
	}
	r.mu.Lock()
	var device *worker
	for _, d := range r.workers {
		if d.host.DPU != nil && d.host.Serial == input.Serial {
			device = d
			break
		}
	}
	r.mu.Unlock()
	if device == nil {
		http.NotFound(w, q)
		return
	}
	status := device.status.Load()
	if status == nil || status.Stage != "succeeded" || status.Credential != "valid" || status.Machine != device.host.DPU.MachineID || r.probe(q.Context(), device.host) != nil {
		http.Error(w, "DPU runtime is unavailable", http.StatusServiceUnavailable)
		return
	}
	device.bootMu.Lock()
	defer device.bootMu.Unlock()
	path := digest(device.host.Label) + ".boot.json"
	var receipt simulatedBoot
	err := r.store.read(path, &receipt)
	if err != nil && !os.IsNotExist(err) {
		http.Error(w, "cannot read boot state", 500)
		return
	}
	previous := receipt
	if err != nil || receipt.Task != input.Task || receipt.Serial != input.Serial || receipt.Machine != status.Machine || receipt.Started.IsZero() {
		receipt = simulatedBoot{Task: input.Task, Serial: input.Serial, Machine: status.Machine, Started: time.Now().UTC()}
	}
	nodes, err := r.nodeBindings()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	if nodes != nil {
		n, err := nodes.currentBoot(receipt)
		if err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		receipt.UEFI = n.UEFI
		receipt.BSP = n.BSP
	}
	if receipt != previous {
		if err = r.store.write(path, receipt); err != nil {
			http.Error(w, "cannot persist boot state", 500)
			return
		}
	}
	device.bootReceipt.Store(&receipt)
	writeJSON(w, 200, receipt)
}
