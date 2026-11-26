// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

func TestDatasetInstancesParallelResumeAndUncertainFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("fail=%v", fail), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			const count = 64
			var mu sync.Mutex
			inventory := map[string]map[string]any{}
			posts := map[string]int{}
			var active, peak, started atomic.Int32
			release := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := strings.TrimPrefix(r.URL.Path, "/v2/org/test-org/nico")
				if r.Method == http.MethodPost && path == "/instance" {
					var payload map[string]any
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
						t.Error(err)
						w.WriteHeader(400)
						return
					}
					name := payload["name"].(string)
					mu.Lock()
					posts[name]++
					mu.Unlock()
					n := active.Add(1)
					defer active.Add(-1)
					for old := peak.Load(); n > old; old = peak.Load() {
						if peak.CompareAndSwap(old, n) {
							break
						}
					}
					if started.Add(1) == stratumSIMDatasetInstanceWorkers {
						close(release)
					}
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
					if fail && payload["machineId"] == "m-9" {
						w.WriteHeader(503)
						return
					}
					payload["id"] = "id-" + name
					mu.Lock()
					inventory[name] = payload
					mu.Unlock()
					writeLifecycleJSON(t, w, 201, payload)
					return
				}
				if r.Method != http.MethodGet {
					t.Errorf("unexpected mutation %s %s", r.Method, path)
					w.WriteHeader(500)
					return
				}
				var response any
				switch path {
				case "/tenant/current":
					response = map[string]any{"id": "tenant", "org": "test-org"}
				case "/tenant/account":
					response = []any{map[string]any{"id": "account", "tenantId": "tenant", "siteCapabilities": []any{map[string]any{"targetedInstanceCreation": true}}}}
				case "/instance/type":
					response = []any{map[string]any{"id": "type", "name": "test-dgx-h100", "siteId": "site"}}
				case "/instance/type/type/machine":
					var rows []any
					for i := 0; i < count; i++ {
						rows = append(rows, map[string]any{"machineId": fmt.Sprintf("m-%d", i), "instanceTypeId": "type"})
					}
					response = rows
				case "/allocation":
					response = []any{
						map[string]any{"id": "compute", "name": "test-compute", "tenantId": "tenant", "siteId": "site", "allocationConstraints": []any{map[string]any{"resourceType": "InstanceType", "resourceTypeId": "type", "constraintType": "Reserved", "constraintValue": count}}},
						map[string]any{"id": "network", "name": "test-network", "tenantId": "tenant", "siteId": "site", "allocationConstraints": []any{map[string]any{"resourceType": "IPBlock", "derivedResourceId": "tenant-block"}}},
					}
				case "/ipblock":
					response = []any{map[string]any{"id": "block", "name": "test-site-ipv4", "siteId": "site"}}
				case "/vpc":
					response = []any{map[string]any{"id": "vpc", "name": "test-vpc", "siteId": "site", "status": "Ready"}, map[string]any{"id": "flat", "name": "test-flat-vpc", "siteId": "site", "status": "Ready"}}
				case "/subnet":
					response = []any{map[string]any{"id": "subnet", "name": "test-subnet", "siteId": "site"}}
				case "/operating-system":
					response = []any{map[string]any{"id": "os", "name": "test-diagnostic-os", "tenantId": "tenant"}}
				case "/sshkeygroup":
					response = []any{map[string]any{"id": "ssh", "name": "test-operators", "tenantId": "tenant"}}
				case "/instance":
					rows := []any{}
					mu.Lock()
					for _, item := range inventory {
						rows = append(rows, item)
					}
					mu.Unlock()
					response = rows
				default:
					t.Errorf("unexpected read %s", path)
					w.WriteHeader(404)
					return
				}
				writeLifecycleJSON(t, w, 200, response)
			}))
			defer server.Close()
			s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "token", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test-org", OpenAPISpec: []byte(nicoUIDataOpenAPIContract), OpenAPISource: "spec.yaml"}})
			spec := NICoUIDataSpec{SiteID: "site", MachineID: "m-0", ResourcePrefix: "test", IPBlockPrefix: "10.250.0.0", IPBlockPrefixLength: 24, SubnetPrefixLength: 24, CreateInstance: true, Machines: map[string]string{}}
			for i := 0; i < count; i++ {
				spec.Machines[fmt.Sprintf("host-%d", i)] = fmt.Sprintf("m-%d", i)
			}
			result, err := s.EnsureNICoUIData(ctx, spec)
			if peak.Load() != stratumSIMDatasetInstanceWorkers {
				t.Fatalf("expected %d concurrent POSTs, got %d; err=%v", stratumSIMDatasetInstanceWorkers, peak.Load(), err)
			}
			if fail {
				if err == nil || nico.IsRetryableMachineFlowReadError(err) {
					t.Fatalf("uncertain POST was not terminal: %v", err)
				}
				if len(result.InstanceIDs) == 0 || len(result.Operations) == 0 {
					t.Fatal("successful partial work was not retained")
				}
				mu.Lock()
				defer mu.Unlock()
				for name, n := range posts {
					if n != 1 {
						t.Errorf("POST replayed for %s: %d", name, n)
					}
				}
				return
			}
			if err != nil || len(result.InstanceIDs) != count {
				t.Fatalf("instances=%d err=%v", len(result.InstanceIDs), err)
			}
			if result.InstanceID != "id-test-host-0-instance" {
				t.Fatal("primary machine mapping changed")
			}
			// The next invocation must read back and reuse all successful creates.
			result, err = s.EnsureNICoUIData(ctx, spec)
			if err != nil || len(result.InstanceIDs) != count || result.Created["instance"] {
				t.Fatalf("resume result=%v err=%v", result, err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(posts) != count {
				t.Fatal("missing create")
			}
			for name, n := range posts {
				if n != 1 {
					t.Errorf("POST replayed for %s: %d", name, n)
				}
			}
		})
	}
}
