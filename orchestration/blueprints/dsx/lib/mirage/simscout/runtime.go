// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

type worker struct {
	bootReceipt       atomic.Pointer[simulatedBoot]
	bootMu            sync.Mutex
	status            atomic.Pointer[sessionStatus]
	mu                sync.Mutex
	host              Host
	record            Record
	rpc               RPC
	stockForge        bool
	inventoryReported bool
	busy              bool
}
type Runtime struct {
	nodeAccessDir string
	nodesMu       sync.Mutex
	nodes         *virtualNodes
	hardwareMu    sync.Mutex
	checkedAt     time.Time
	hardwareError error
	mu            sync.Mutex
	store         *Store
	config        *Config
	workers       []*worker
	limit         int
	interval      time.Duration
	http          *http.Client
	dial          func(context.Context, Config, Host, Record) (RPC, error)
}

func New(store *Store, workers int) (*Runtime, error) {
	if workers < 1 || workers > 128 {
		return nil, fmt.Errorf("workers must be 1 to 128")
	}
	return &Runtime{store: store, limit: workers, interval: 5 * time.Second, http: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, dial: dial}, nil
}
func (r *Runtime) Admit(c Config) error {
	if e := c.Validate(); e != nil {
		return e
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.config != nil {
		if digest(*r.config) != digest(c) {
			return fmt.Errorf("fleet configuration differs; use separate owned state")
		}
		return nil
	}
	var previous Config
	e := r.store.read("config.json", &previous)
	if e == nil && previous.DPUFleet() && c.DPUFleet() {
		previous.ProbeImage = c.ProbeImage
	} // Device credentials bind to individual identities, independently of the DPU binary.
	if e == nil && digest(previous) != digest(c) {
		return fmt.Errorf("saved fleet configuration differs")
	}
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	nodes, err := r.nodeBindings()
	if err != nil && !errors.Is(err, errNodeBindingsPending) {
		return err
	}
	ws := make([]*worker, 0, len(c.Hosts))
	for _, h := range c.Hosts {
		v, e := r.store.load(h)
		if e != nil {
			return e
		}
		w := &worker{host: h, record: v}
		if nodes != nil && nodes.Devices[h.Serial].StockForge {
			if !nodes.KubeletManaged || h.DPU == nil || v.Stage != "succeeded" || v.MachineID != h.DPU.MachineID || v.Action != "" {
				return fmt.Errorf("cannot transfer incomplete DPU identity %s to stock agent", h.Serial)
			}
			w.stockForge = true
		}
		w.publish()
		ws = append(ws, w)
	}
	if e = r.store.write("config.json", c); e != nil {
		return e
	}
	r.config = &c
	r.workers = ws
	return nil
}
func (r *Runtime) Run(ctx context.Context) {
	jobs := make(chan *worker, r.limit)
	var wg sync.WaitGroup
	for range r.limit {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for w := range jobs {
				e := r.step(ctx, w)
				if e == nil {
					e = r.reportVirtualNode(ctx, w)
				}
				if e != nil {
					w.record.LastError = e.Error()
				} else {
					w.record.LastError = ""
				}
				w.publish()
				w.mu.Lock()
				w.busy = false
				w.mu.Unlock()
			}
		}()
	}
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	defer func() {
		close(jobs)
		wg.Wait()
		for _, w := range r.workers {
			if w.rpc != nil {
				w.rpc.Close()
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.mu.Lock()
			ws := append([]*worker(nil), r.workers...)
			r.mu.Unlock()
			for _, w := range ws {
				if !w.mu.TryLock() {
					continue
				}
				if w.busy || w.record.Stage == "unknown" || w.record.Stage == "rejected" {
					w.mu.Unlock()
					continue
				}
				w.busy = true
				w.mu.Unlock()
				select {
				case jobs <- w:
				case <-ctx.Done():
					return
				}
			}
		}
	}
}
func (r *Runtime) get(ctx context.Context, path string) (map[string]any, error) {
	request, e := http.NewRequestWithContext(ctx, http.MethodGet, r.config.HardwareURL+path, nil)
	if e != nil {
		return nil, e
	}
	v, e := r.http.Do(request)
	if e != nil {
		return nil, fmt.Errorf("hardware observation unavailable")
	}
	defer v.Body.Close()
	if v.StatusCode != 200 {
		return nil, fmt.Errorf("hardware observation returned HTTP %d", v.StatusCode)
	}
	var d struct {
		Success bool           `json:"success"`
		Data    map[string]any `json:"data"`
	}
	if e = json.NewDecoder(io.LimitReader(v.Body, 4<<20)).Decode(&d); e != nil || !d.Success {
		return nil, fmt.Errorf("invalid hardware observation")
	}
	return d.Data, nil
}
func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }
func list(v any) []any         { a, _ := v.([]any); return a }
func str(v any) string         { s, _ := v.(string); return s }
func (r *Runtime) probe(ctx context.Context, h Host) error {
	if e := r.checkHardware(ctx); e != nil {
		return e
	}
	v, e := r.get(ctx, "/api/v1/simulators/"+url.PathEscape(h.Label))
	if e != nil {
		return e
	}
	if v["label"] != h.Label || v["running"] != true {
		return fmt.Errorf("selected simulated device is not running")
	}
	return nil
}
func (r *Runtime) mutation(ctx context.Context, w *worker, name, key string, p map[string]any) (map[string]any, error) {
	operation := name + ":" + key
	if w.record.Completed[operation] {
		return map[string]any{}, nil
	}
	if len(w.record.Completed) >= 8192 {
		return nil, fmt.Errorf("action journal capacity requires explicit maintenance")
	}
	w.record.Action = operation
	if e := r.store.save(w.host, w.record); e != nil {
		return nil, e
	}
	v, e := w.rpc.Call(ctx, name, p)
	if e != nil {
		w.record.Stage = "unknown"
		w.record.LastError = e.Error()
		_ = r.store.save(w.host, w.record)
		return nil, e
	}
	if w.record.Completed == nil {
		w.record.Completed = map[string]bool{}
	}
	w.record.Completed[operation] = true
	w.record.Action = ""
	if e = r.store.save(w.host, w.record); e != nil {
		w.record.Stage = "unknown"
		return nil, e
	}
	return v, nil
}

func (r *Runtime) checkHardware(ctx context.Context) error {
	r.hardwareMu.Lock()
	defer r.hardwareMu.Unlock()
	if time.Since(r.checkedAt) < time.Second {
		return r.hardwareError
	}
	data, e := r.get(ctx, "/api/v1/datacenter/inventory")
	if e == nil {
		i := obj(data["inventory"])
		if data["loaded"] != true || i["deployment_generation"] != float64(r.config.HardwareGeneration) || i["static_revision"] != r.config.HardwareRevision {
			e = fmt.Errorf("hardware inventory identity changed; no Scout mutation sent")
		}
	}
	r.checkedAt = time.Now()
	r.hardwareError = e
	return e
}
