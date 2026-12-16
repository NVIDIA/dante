// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"encoding/json"
	"net/http"
)

// Handler exposes only admission and credential-free observations on the private
// Pod network. Core and hardware targets are fixed by the container command.
func (r *Runtime) Handler(endpoint, hardware, image string) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /simulated-boot", r.boot)
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, q *http.Request) { writeJSON(w, 200, map[string]any{"healthy": true}) })
	m.HandleFunc("POST /config", func(w http.ResponseWriter, q *http.Request) {
		var c Config
		decoder := json.NewDecoder(http.MaxBytesReader(w, q.Body, 8<<20))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&c) != nil || c.Endpoint != endpoint || c.HardwareURL != hardware || c.CAFile != "/trust/core-ca.pem" || c.ProbeImage != image {
			writeJSON(w, 400, map[string]any{"error": "invalid or out-of-scope fleet configuration"})
			return
		}
		if e := r.Admit(c); e != nil {
			writeJSON(w, 409, map[string]any{"error": e.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"success": true, "config_sha256": digest(c)})
	})
	m.HandleFunc("GET /status", func(w http.ResponseWriter, q *http.Request) {
		r.mu.Lock()
		ws := append([]*worker(nil), r.workers...)
		r.mu.Unlock()
		sessions := []any{}
		for _, s := range ws {
			if v := s.status.Load(); v != nil {
				item := *v
				item.Boot = s.bootReceipt.Load()
				sessions = append(sessions, item)
			}
		}

		writeJSON(w, 200, map[string]any{"success": true, "data": map[string]any{"sessions": sessions}})
	})
	return m
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type sessionStatus struct {
	StockForge bool           `json:"stock_forge,omitempty"`
	SourceIP   string         `json:"source_ip,omitempty"`
	Serial     string         `json:"serial,omitempty"`
	Boot       *simulatedBoot `json:"boot,omitempty"`
	Equipment  string         `json:"equipment"`
	Role       string         `json:"role"`
	Stage      string         `json:"session_stage"`
	Machine    string         `json:"machine_id"`
	Action     string         `json:"action_state"`
	Credential string         `json:"credential_state"`
	Error      string         `json:"last_error,omitempty"`
}

func (w *worker) publish() {
	v := &sessionStatus{Equipment: w.host.Label, Role: "scout", Stage: w.record.Stage, Machine: w.record.MachineID, Action: "idle", Credential: "absent", Error: w.record.LastError}
	if w.host.DPU != nil {
		v.Role = "dpu"
		v.StockForge = w.stockForge
		v.Serial = w.host.Serial
		v.SourceIP = w.host.SourceIP
	}
	if len(w.record.Certificate) > 0 {
		v.Credential = "valid"
	}
	if w.record.Stage == "unknown" || w.record.Stage == "rejected" {
		v.Action = w.record.Stage
	}
	w.status.Store(v)
}
