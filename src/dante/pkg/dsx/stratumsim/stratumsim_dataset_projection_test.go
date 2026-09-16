// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

func TestDatasetRESTProjectionParallelAndTokenRefresh(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var auth, started, active, peak atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			auth.Add(1)
			writeLifecycleJSON(t, w, 200, map[string]string{"access_token": "refreshed"})
			return
		}
		if r.Header.Get("Authorization") != "Bearer refreshed" {
			t.Error("stale token")
		}
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if strings.Contains(r.URL.Path, "/expected-machine/") {
			n := active.Add(1)
			defer active.Add(-1)
			for old := peak.Load(); n > old; old = peak.Load() {
				if peak.CompareAndSwap(old, n) {
					break
				}
			}
			if started.Add(1) == 20 {
				close(release)
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			writeLifecycleJSON(t, w, 200, map[string]string{"id": id, "machineId": "m-" + strings.TrimPrefix(id, "e-")})
		} else {
			writeLifecycleJSON(t, w, 200, map[string]string{"id": id, "siteId": "site", "status": "Ready"})
		}
	}))
	defer server.Close()
	s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "expired", datasetTokenRefresh: time.Now().Add(-time.Minute), req: nico.LifecycleRequest{BaseURL: server.URL, TokenURL: server.URL + "/token", Organization: "test"}})
	var hosts []StratumSIMDatasetRESTHost
	for i := 0; i < 64; i++ {
		hosts = append(hosts, StratumSIMDatasetRESTHost{fmt.Sprint(i), fmt.Sprintf("e-%d", i), fmt.Sprintf("m-%d", i)})
	}
	result, err := s.WaitForStratumSIMDatasetRESTHosts(ctx, "site", hosts, time.Millisecond)
	if err != nil || len(result) != 64 || peak.Load() != 20 || auth.Load() != 1 || active.Load() != 0 {
		t.Fatalf("results=%d peak=%d auth=%d active=%d err=%v", len(result), peak.Load(), auth.Load(), active.Load(), err)
	}
	for _, host := range hosts {
		if result[host.Label] != host.MachineID {
			t.Fatal("cross-host result")
		}
	}
}

func TestDatasetRESTProjectionGuardsAndReadRetries(t *testing.T) {
	for _, mode := range []string{"expected", "link", "machine", "site", "retry", "pending", "unlinked", "machine-retry", "cancel", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			var reads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Error("projection mutated state")
				}
				n := reads.Add(1)
				if mode == "retry" && n == 1 {
					w.WriteHeader(503)
					return
				}
				if mode == "machine-retry" && n == 2 {
					w.WriteHeader(503)
					return
				}
				if strings.Contains(r.URL.Path, "/expected-machine/") {
					id, machine := "expected", "machine"
					if mode == "expected" {
						id = "foreign"
					}
					if mode == "link" {
						machine = "foreign"
					}
					if mode == "unlinked" && n == 1 {
						machine = ""
					}
					writeLifecycleJSON(t, w, 200, map[string]string{"id": id, "machineId": machine})
				} else {
					id, site := "machine", "site"
					if mode == "machine" {
						id = "foreign"
					}
					if mode == "site" {
						site = "foreign"
					}
					status := "InUse"
					if mode == "pending" && n == 2 {
						status = "Initializing"
					}
					writeLifecycleJSON(t, w, 200, map[string]string{"id": id, "siteId": site, "status": status})
				}
			}))
			defer server.Close()
			s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test"}})
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if mode == "cancel" {
				cancel()
			}
			hosts := []StratumSIMDatasetRESTHost{{"host", "expected", "machine"}}
			if mode == "duplicate" {
				hosts = append(hosts, hosts[0])
			}
			result, err := s.WaitForStratumSIMDatasetRESTHosts(ctx, "site", hosts, time.Millisecond)
			if mode == "retry" || mode == "pending" || mode == "unlinked" || mode == "machine-retry" {
				wantReads := int32(3)
				if mode == "pending" || mode == "machine-retry" {
					wantReads = 4
				}
				if err != nil || result["host"] != "machine" || reads.Load() != wantReads {
					t.Fatalf("result=%v reads=%d err=%v", result, reads.Load(), err)
				}
				return
			}
			if err == nil {
				t.Fatal("invalid projection accepted")
			}
			if mode == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if (mode == "cancel" || mode == "duplicate") && reads.Load() != 0 {
				t.Fatal("request before validation")
			}
		})
	}
}

func TestDatasetRESTProjectionDryRun(t *testing.T) {
	s := newTestMachineFlowSession(t, testMachineFlowSession{dryRun: true})
	result, err := s.WaitForStratumSIMDatasetRESTHosts(context.Background(), "site", []StratumSIMDatasetRESTHost{{"host", "expected", "machine"}}, time.Second)
	if err != nil || result["host"] != "machine" {
		t.Fatalf("result=%v err=%v", result, err)
	}
}
