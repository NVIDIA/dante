// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestDatasetInstanceWorkersDrainInFlight(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var started, finished atomic.Int32
	release := make(chan struct{})
	err := forEachStratumSIMDatasetInstance(ctx, 100, func(ctx context.Context, index int) error {
		if started.Add(1) == stratumSIMDatasetInstanceWorkers {
			close(release)
		}
		<-release
		if index == 0 {
			return fmt.Errorf("one POST failed")
		}
		select {
		case <-ctx.Done():
			t.Error("sibling failure cancelled an accepted write")
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
			finished.Add(1)
			return nil
		}
	})
	if err == nil || started.Load() != stratumSIMDatasetInstanceWorkers || finished.Load() != stratumSIMDatasetInstanceWorkers-1 {
		t.Fatalf("started=%d finished=%d err=%v", started.Load(), finished.Load(), err)
	}
}

func TestDatasetInstanceRecoveryDryRunAndScope(t *testing.T) {
	s := newTestMachineFlowSession(t, testMachineFlowSession{dryRun: true})
	req := datasetLeaseTestRequest()
	hosts := map[string]StratumSIMHostRequest{"machine": req}
	if err := s.EnableStratumSIMDatasetInstanceRecovery(Client{}, &ClientCertificate{}, hosts); err != nil {
		t.Fatal(err)
	}
	if s.datasetInstances != nil {
		t.Fatal("dry run configured live compensation")
	}
	req.Enabled = false
	hosts["machine"] = req
	if err := s.EnableStratumSIMDatasetInstanceRecovery(Client{}, &ClientCertificate{}, hosts); err == nil {
		t.Fatal("disabled simulated identity accepted")
	}
}

func testDatasetOrphan(t *testing.T) stratumSIMCoreInstance {
	t.Helper()
	var result stratumSIMCoreInstance
	err := json.Unmarshal([]byte(`{"id":{"value":"11111111-1111-4111-8111-111111111111"},"machine_id":{"id":"machine"},"metadata":{"name":"host-instance","labels":[{"key":"dante.nvidia.com/source","value":"stratumsim"}]},"config":{"tenant":{"tenant_organization_id":"test-org"},"os":{"ipxe":{"ipxe_script":"#!ipxe\necho DANTE StratumSIM integration\nexit"}},"network":{"auto_config":{"vpc_id":{"value":"vpc"}}}}}`), &result)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestDatasetOrphanOwnership(t *testing.T) {
	for _, field := range []string{"valid", "id", "machine", "name", "org", "vpc", "os", "label"} {
		t.Run(field, func(t *testing.T) {
			row := testDatasetOrphan(t)
			switch field {
			case "id":
				row.ID.Value = ""
			case "machine":
				row.Machine.ID = "foreign"
			case "name":
				row.Metadata.Name = "foreign"
			case "org":
				row.Config.Tenant.Org = "foreign"
			case "vpc":
				row.Config.Network.Auto.VPC.Value = "foreign"
			case "os":
				row.Config.OS.IPXE.Script = "real boot script"
			case "label":
				row.Metadata.Labels = nil
			}
			err := validateStratumSIMOrphan(row, "host-instance", "machine", "test-org", "vpc")
			if (err == nil) != (field == "valid") {
				t.Fatalf("unexpected ownership decision: %v", err)
			}
		})
	}
}

func TestDatasetInstanceRecovery(t *testing.T) {
	for _, mode := range []string{"empty", "existing", "late-rest", "orphan", "post-timeout", "unknown-post", "forbidden", "foreign", "ambiguous", "changed", "host-mismatch", "exact-present", "release-error", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			orphan := testDatasetOrphan(t)
			var reads, posts, releases, finds atomic.Int32
			present := mode != "empty" && mode != "post-timeout" && mode != "unknown-post" && mode != "forbidden"
			rest := nicoNamedResource{ID: orphan.ID.Value, Name: "host-instance", MachineID: "machine", TenantID: "tenant"}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				path := strings.TrimPrefix(req.URL.Path, "/v2/org/test-org/nico")
				if req.Method == http.MethodPost {
					n := posts.Add(1)
					if mode == "forbidden" {
						w.WriteHeader(403)
						return
					}
					if mode == "unknown-post" || (mode == "post-timeout" && n == 1) {
						w.WriteHeader(500)
						return
					}
					writeLifecycleJSON(t, w, 201, rest)
					return
				}
				if req.Method != http.MethodGet {
					t.Errorf("unexpected mutation: %s", req.Method)
					w.WriteHeader(500)
					return
				}
				switch {
				case path == "/instance":
					if req.URL.Query().Get("machineId") != "machine" {
						t.Error("unscoped recovery read")
					}
					n := reads.Add(1)
					rows := []nicoNamedResource{}
					if mode == "existing" || (mode == "late-rest" && n >= 2) {
						rows = append(rows, rest)
					}
					writeLifecycleJSON(t, w, 200, rows)
				case strings.HasPrefix(path, "/instance/"):
					if mode == "exact-present" {
						writeLifecycleJSON(t, w, 200, rest)
					} else {
						w.WriteHeader(404)
					}
				case path == "/machine/machine":
					writeLifecycleJSON(t, w, 200, map[string]any{"id": "machine", "status": "Ready"})
				default:
					t.Errorf("unexpected path %s", path)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "token", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test-org"}})
			s.datasetInstances = &stratumSIMDatasetInstanceRecovery{
				settle: time.Millisecond, poll: 2 * time.Millisecond, budget: time.Second,
				find: func(context.Context, string) ([]stratumSIMCoreInstance, error) {
					n := finds.Add(1)
					if (!present && !(mode == "post-timeout" && posts.Load() > 0)) || releases.Load() > 0 {
						return nil, nil
					}
					row := orphan
					if mode == "foreign" {
						row.Config.Tenant.Org = "foreign"
					}
					if mode == "changed" && n > 1 {
						row.ID.Value = "22222222-2222-4222-8222-222222222222"
					}
					if mode == "ambiguous" {
						return []stratumSIMCoreInstance{row, row}, nil
					}
					return []stratumSIMCoreInstance{row}, nil
				},
				verifyHost: func(context.Context, string) error {
					if mode == "host-mismatch" {
						return fmt.Errorf("mismatch")
					}
					return nil
				},
				release: func(_ context.Context, id string) error {
					if id != orphan.ID.Value {
						t.Error("wrong release target")
					}
					releases.Add(1)
					if mode == "release-error" {
						return fmt.Errorf("uncertain release")
					}
					return nil
				},
				scout: func(context.Context, string) (string, error) { return "Ready", nil },
			}
			ctx := context.Background()
			if mode == "deadline" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, time.Millisecond)
				defer cancel()
				s.datasetInstances.settle = time.Second
			}
			row, _, _, err := s.ensureStratumSIMDatasetInstance(ctx, "host-instance", map[string]any{"machineId": "machine", "vpcId": "vpc"}, func(r nicoNamedResource) bool { return r.MachineID == "machine" && r.TenantID == "tenant" }, nil)
			switch mode {
			case "empty", "existing", "late-rest", "orphan", "post-timeout":
				if err != nil || row.ID == "" {
					t.Fatalf("row=%v err=%v", row, err)
				}
			default:
				if err == nil {
					t.Fatal("unsafe recovery succeeded")
				}
			}
			wantReleases := int32(0)
			if mode == "orphan" || mode == "post-timeout" || mode == "release-error" {
				wantReleases = 1
			}
			if releases.Load() != wantReleases {
				t.Fatalf("releases=%d want=%d err=%v", releases.Load(), wantReleases, err)
			}
			wantPosts := int32(0)
			if mode == "empty" || mode == "orphan" || mode == "unknown-post" || mode == "forbidden" {
				wantPosts = 1
			}
			if mode == "post-timeout" {
				wantPosts = 2
			}
			if posts.Load() != wantPosts {
				t.Fatalf("posts=%d want=%d err=%v", posts.Load(), wantPosts, err)
			}
			// REST intentionally sanitizes transport errors, so expiration during
			// a GET may not retain the wrapped deadline. The operation must still
			// fail without releasing or creating anything after expiration.
			if mode == "deadline" && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
				t.Fatalf("recovery did not respect its deadline: %v", err)
			}
		})
	}
}

func TestDatasetUncertainCreateWaitsForDelayedEvidenceWithoutReplay(t *testing.T) {
	for _, mode := range []string{"late-rest", "transport-late-rest", "transport-absent", "late-core", "rest-unavailable", "core-unavailable", "conflict", "forbidden-read", "bad-request", "absent", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			var posts, readsAfterPost, findsAfterPost atomic.Int32
			orphan := testDatasetOrphan(t)
			rest := nicoNamedResource{ID: orphan.ID.Value, Name: "host-instance", MachineID: "machine", TenantID: "tenant"}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method == http.MethodPost {
					posts.Add(1)
					if strings.HasPrefix(mode, "transport-") {
						conn, _, err := w.(http.Hijacker).Hijack()
						if err != nil {
							t.Error(err)
							return
						}
						conn.Close()
						return
					}
					if mode == "cancelled" {
						cancel()
					}
					if mode == "bad-request" {
						w.WriteHeader(400)
					} else {
						w.WriteHeader(500)
					}
					return
				}
				if req.Method != http.MethodGet || !strings.HasSuffix(req.URL.Path, "/instance") || req.URL.Query().Get("machineId") != "machine" {
					t.Errorf("unexpected recovery request: %s %s", req.Method, req.URL)
					w.WriteHeader(500)
					return
				}
				var n int32
				if posts.Load() > 0 {
					n = readsAfterPost.Add(1)
				}
				if mode == "forbidden-read" && n > 0 {
					w.WriteHeader(403)
					return
				}
				if mode == "rest-unavailable" && n == 1 {
					w.WriteHeader(503)
					return
				}
				rows := []nicoNamedResource{}
				if n >= 4 && mode != "absent" && mode != "transport-absent" {
					row := rest
					if mode == "conflict" {
						row.TenantID = "foreign"
					}
					rows = append(rows, row)
				}
				writeLifecycleJSON(t, w, 200, rows)
			}))
			defer server.Close()
			s := newTestMachineFlowSession(t, testMachineFlowSession{client: newTestLifecycleHTTPClient(server.Client(), false), token: "token", req: nico.LifecycleRequest{BaseURL: server.URL, Organization: "test-org"}})
			s.datasetInstances = &stratumSIMDatasetInstanceRecovery{
				settle: 50 * time.Millisecond, poll: time.Millisecond, budget: time.Second,
				find: func(context.Context, string) ([]stratumSIMCoreInstance, error) {
					if posts.Load() == 0 {
						return nil, nil
					}
					n := findsAfterPost.Add(1)
					if mode == "core-unavailable" && n == 1 {
						return nil, status.Error(codes.Unavailable, "temporary Core outage")
					}
					if mode == "late-core" && n >= 2 {
						return []stratumSIMCoreInstance{orphan}, nil
					}
					return nil, nil
				},
				verifyHost: func(context.Context, string) error {
					t.Error("unexpected compensation")
					return errors.New("unexpected compensation")
				},
				release: func(context.Context, string) error {
					t.Error("unexpected release")
					return errors.New("unexpected release")
				},
				scout: func(context.Context, string) (string, error) {
					t.Error("unexpected Scout")
					return "", errors.New("unexpected Scout")
				},
			}
			row, created, _, err := s.ensureStratumSIMDatasetInstance(ctx, "host-instance", map[string]any{"machineId": "machine", "vpcId": "vpc"}, func(r nicoNamedResource) bool { return r.MachineID == "machine" && r.TenantID == "tenant" }, nil)
			if mode == "late-rest" || mode == "transport-late-rest" || mode == "late-core" || mode == "rest-unavailable" || mode == "core-unavailable" {
				if err != nil || row.ID != rest.ID || created {
					t.Fatalf("row=%v created=%v err=%v", row, created, err)
				}
			} else if err == nil {
				t.Fatal("unsafe or unresolved create succeeded")
			}
			if posts.Load() != 1 {
				t.Fatalf("uncertain POST replayed: %d", posts.Load())
			}
			if (mode == "absent" || mode == "transport-absent") && readsAfterPost.Load() < 2 {
				t.Fatal("gave up on first empty observation")
			}
			if mode == "bad-request" && readsAfterPost.Load() != 0 {
				t.Fatal("retried permanent rejection")
			}
			if mode == "forbidden-read" && readsAfterPost.Load() != 1 {
				t.Fatal("retried forbidden read")
			}
		})
	}
}
