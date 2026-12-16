// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Each device has one handler shared by its published and Pod-local listeners.
// Serialize system resets through the upstream response and the durable receipt.
type chassisPower struct {
	mu                      sync.Mutex
	dir, ip, serial, system string
}

type powerReceipt struct {
	Serial   string `json:"serial"`
	Action   string `json:"action"`
	At       int64  `json:"at"`
	LastDown int64  `json:"last_down"`
}

func (p *chassisPower) record(action string) error {
	path := filepath.Join(p.dir, "chassis-power-"+p.ip+".json")
	var receipt powerReceipt
	raw, err := os.ReadFile(path)
	if err == nil {
		if json.Unmarshal(raw, &receipt) != nil || receipt.Serial != p.serial {
			return fmt.Errorf("chassis power identity mismatch")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	now := time.Now().UnixNano()
	if now <= receipt.At {
		now = receipt.At + 1
	}
	receipt.Serial, receipt.Action, receipt.At = p.serial, action, now
	switch action {
	case "ForceOff", "GracefulShutdown", "ForceRestart", "GracefulRestart", "PowerCycle":
		receipt.LastDown = now
	}
	f, err := os.CreateTemp(p.dir, ".chassis-power-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(receipt)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (p *chassisPower) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || strings.TrimSuffix(r.URL.Path, "/") != "/redfish/v1/Systems/"+p.system+"/Actions/ComputerSystem.Reset" {
			next.ServeHTTP(w, r)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			http.Error(w, "invalid system reset body", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		var req struct{ ResetType string }
		if json.Unmarshal(raw, &req) == nil {
			switch req.ResetType {
			case "On", "ForceOn", "ForceOff", "GracefulShutdown", "PowerCycle", "ForceRestart", "GracefulRestart":
				p.mu.Lock()
				defer p.mu.Unlock()
				r = r.WithContext(context.WithValue(r.Context(), bmcMutationKey{}, func() error { return p.record(req.ResetType) }))
			}
		}
		next.ServeHTTP(w, r)
	})
}
