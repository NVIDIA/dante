// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestDatasetStressStartsOnlyValidatedSelectionConcurrently(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ctx, _ = WithDatasetPerformance(ctx, "stress")
	selected := make([]StratumSIMDatasetEquipment, 32)
	for index := range selected {
		selected[index] = StratumSIMDatasetEquipment{Label: fmt.Sprintf("host-%d", index), Type: "test-compute-tray", Enabled: true,
			Protocols: []StratumSIMDatasetProtocol{{Type: "Redfish"}}}
	}
	var mu sync.Mutex
	running := map[string]bool{}
	var posts, active, peak atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		if r.Method == http.MethodGet {
			mu.Lock()
			items := make([]stratumSIMDatasetStatus, len(selected))
			for index, item := range selected {
				items[index] = stratumSIMDatasetStatus{Label: item.Label, Type: item.Type, Running: running[item.Label]}
			}
			mu.Unlock()
			data = map[string]any{"simulators": items, "total": len(items)}
		} else {
			n := active.Add(1)
			defer active.Add(-1)
			for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
			}
			if posts.Add(1) == 16 {
				close(release)
			}
			select {
			case <-release:
			case <-ctx.Done():
				return
			}
			label := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/simulators/"), "/start")
			mu.Lock()
			running[label] = true
			mu.Unlock()
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
	}))
	defer server.Close()
	c := NewClient("")
	bad := append(append([]StratumSIMDatasetEquipment{}, selected...), StratumSIMDatasetEquipment{Label: "foreign", Type: "test-compute-tray"})
	if err := c.StartStratumSIMDatasetEquipment(ctx, server.URL, bad); err == nil || posts.Load() != 0 {
		t.Fatal("selection must be fully validated before any POST")
	}
	assert.NilError(t, c.StartStratumSIMDatasetEquipment(ctx, server.URL, selected))
	assert.Equal(t, posts.Load(), int32(32))
	assert.Equal(t, peak.Load(), int32(16))
	assert.NilError(t, c.StartStratumSIMDatasetEquipment(ctx, server.URL, selected))
	assert.Equal(t, posts.Load(), int32(32)) // Already-running listeners are not restarted.
}

func TestDatasetRedfishReadRetriesOnlyTransientFailures(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		status, failures, calls int
		wantError               bool
	}{
		{name: "recovers unavailable", status: 503, failures: 1, calls: 2},
		{name: "bounded unavailable", status: 503, failures: 5, calls: 3, wantError: true},
		{name: "recovers transient not found", status: 404, failures: 1, calls: 2},
		{name: "persistent not found is bounded", status: 404, failures: 5, calls: 3, wantError: true},
		{name: "unauthorized is terminal", status: 401, failures: 5, calls: 1, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				assert.Equal(t, r.Method, http.MethodGet)
				if calls <= tc.failures {
					w.WriteHeader(tc.status)
					return
				}
				fmt.Fprint(w, `{"Members":[]}`)
			}))
			defer server.Close()
			var document map[string]any
			err := readStratumSIMDatasetRedfish(context.Background(), server.URL, "test-host", "/redfish/v1/Managers", &document)
			assert.Equal(t, err != nil, tc.wantError)
			assert.Equal(t, calls, tc.calls)
		})
	}
}

const datasetTestYAML = `name: Test facility
metadata:
  datacenter_id: test
  datacenter_name: Test facility
  version: 1.0.0
  last_updated: 2026-09-10
  description: Original description
equipment:
  - {label: power, type: power-distribution-unit}
  - {label: rack-a, type: test-rack, parent: power}
  - {label: bus, type: busbar, container: rack-a, feeds: [{parent: power, role: Primary}]}
  - label: host-a
    type: test-compute-tray
    parent: bus
    container: rack-a
    protocols: [{type: Redfish, address: 0.0.0.0, port: 40000, password: do-not-report}]
  - {label: rack-b, type: test-rack, parent: power}
  - {label: host-b, type: test-compute-tray, container: rack-b, protocols: [{type: Redfish, address: 0.0.0.0, port: 40001}]}
`

func TestStratumSIMDatasetPreservesConfigurationAndSelectsPhysicalRack(t *testing.T) {
	d, err := ParseStratumSIMDataset([]byte(datasetTestYAML))
	assert.NilError(t, err)
	assert.Equal(t, len(d.SHA256), 64)
	assert.Equal(t, len(d.Equipment), 6)
	assert.Equal(t, d.TypeCounts["test-rack"], 2)
	assert.Assert(t, strings.Contains(string(d.Payload), `"last_updated":"2026-09-10"`))
	assert.Assert(t, strings.Contains(string(d.Payload), `"feeds":[{"parent":"power","role":"Primary"}]`))
	assert.Assert(t, strings.Contains(string(d.Payload), "do-not-report"))
	report, err := json.Marshal(d)
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(string(report), "do-not-report"))
	selected, err := SelectStratumSIMDatasetRacks(*d, nil)
	assert.NilError(t, err)
	assert.Equal(t, len(selected), 3)
	for _, item := range selected {
		assert.Assert(t, item.Label != "host-b" && item.Label != "power")
	}
	_, err = SelectStratumSIMDatasetRacks(*d, []string{"missing"})
	assert.ErrorContains(t, err, "unknown")
}

func TestStratumSIMDatasetRejectsInvalidDocuments(t *testing.T) {
	for name, input := range map[string]string{
		"runtime-config":    "api: {port: 8088}",
		"empty":             "equipment: []",
		"multiple":          datasetTestYAML + "---\nname: another",
		"duplicate-label":   strings.Replace(datasetTestYAML, "label: host-b", "label: host-a", 1),
		"duplicate-key":     "equipment: []\nequipment: []",
		"missing-container": strings.Replace(datasetTestYAML, "container: rack-a", "container: absent", 1),
		"missing-feed":      strings.Replace(datasetTestYAML, "feeds: [{parent: power", "feeds: [{parent: absent", 1),
		"cycle":             strings.Replace(datasetTestYAML, "type: test-rack, parent: power", "type: test-rack, parent: rack-a", 1),
		"collision":         strings.Replace(datasetTestYAML, "port: 40001", "port: 40000", 1),
		"auto-start":        "auto_start: true\n" + datasetTestYAML,
	} {
		t.Run(name, func(t *testing.T) { _, err := ParseStratumSIMDataset([]byte(input)); assert.Assert(t, err != nil) })
	}
}

func TestStratumSIMDatasetRejectsEscapingWorkspaceSymlink(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.yaml")
	assert.NilError(t, os.WriteFile(outside, []byte(datasetTestYAML), 0600))
	assert.NilError(t, os.Symlink(outside, filepath.Join(root, "escape.yaml")))
	_, err := ReadStratumSIMDataset(root, "escape.yaml")
	assert.ErrorContains(t, err, "inside the DANTE workspace")
	assert.NilError(t, os.WriteFile(filepath.Join(root, "equipment.yaml"), []byte(datasetTestYAML), 0600))
	_, err = ReadStratumSIMDataset(root, "equipment.yaml")
	assert.NilError(t, err)
}

func TestStratumSIMDatasetLoadAndRetryNeverReplaceOrStart(t *testing.T) {
	d, err := ParseStratumSIMDataset([]byte(datasetTestYAML))
	assert.NilError(t, err)
	loaded := false
	foreign := false
	posts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case "/api/v1/deployments/current":
			marker := "\n" + stratumSIMDatasetMarker(*d)
			if foreign {
				marker = "not-owned"
			}
			data = map[string]any{"loaded": loaded, "datacenter": map[string]string{"description": marker}}
		case "/api/v1/simulators":
			items := []map[string]any{}
			if loaded {
				for _, item := range d.Equipment {
					items = append(items, map[string]any{"label": item.Label, "equipment_type": item.Type, "running": false})
				}
			}
			data = map[string]any{"simulators": items, "total": len(items)}
		case "/api/v1/config/load":
			assert.Equal(t, r.Method, http.MethodPost)
			assert.Assert(t, !loaded)
			posts++
			loaded = true
			data = map[string]any{"failures": []any{}}
		default:
			t.Errorf("unexpected API operation %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
			return
		}
		assert.NilError(t, json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data}))
	}))
	defer server.Close()
	c := NewRemoteClient(nil, "")
	first, err := c.LoadStratumSIMDataset(context.Background(), server.URL, d)
	assert.NilError(t, err)
	assert.Assert(t, first.Loaded && !first.Reused && first.Running == 0)
	second, err := c.LoadStratumSIMDataset(context.Background(), server.URL, d)
	assert.NilError(t, err)
	assert.Assert(t, second.Reused)
	assert.Equal(t, posts, 1)
	foreign = true
	_, err = c.LoadStratumSIMDataset(context.Background(), server.URL, d)
	assert.ErrorContains(t, err, "refusing to replace")
	assert.Equal(t, posts, 1)
}

func TestStratumSIMDatasetPaginationAndDuplicateDetection(t *testing.T) {
	duplicate := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		items := []map[string]string{}
		start, count := 0, 100
		if page == "2" {
			start, count = 100, 1
		}
		if duplicate {
			start = 0
		}
		for i := start; i < start+count; i++ {
			items = append(items, map[string]string{"label": fmt.Sprintf("host-%d", i), "equipment_type": "test"})
		}
		assert.NilError(t, json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"simulators": items, "total": 101}}))
	}))
	defer server.Close()
	items, err := readStratumSIMDatasetInventory(context.Background(), server.URL)
	assert.NilError(t, err)
	assert.Equal(t, len(items), 101)
	duplicate = true
	_, err = readStratumSIMDatasetInventory(context.Background(), server.URL)
	assert.ErrorContains(t, err, "duplicate")
}

func TestStratumSIMDatasetDryRunDoesNotContactSimulator(t *testing.T) {
	old := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = old })
	d, err := ParseStratumSIMDataset([]byte(datasetTestYAML))
	assert.NilError(t, err)
	r, err := NewRemoteClient(nil, "").LoadStratumSIMDataset(context.Background(), "http://127.0.0.1:1", d)
	assert.NilError(t, err)
	assert.Assert(t, r.Loaded)
	assert.Equal(t, r.Running, 0)
	selected, err := SelectStratumSIMDatasetRacks(*d, nil)
	assert.NilError(t, err)
	plan, err := NewRemoteClient(nil, "").InspectStratumSIMDatasetModel(context.Background(), "http://127.0.0.1:1", *d, selected)
	assert.NilError(t, err)
	assert.Assert(t, plan.Planned)
	assert.Assert(t, plan.Model == nil && plan.Enrollment == nil)
	assert.NilError(t, ValidateStratumSIMDatasetEnrollment(plan))
	dante_exec.DefaultExecMode = "standard"
	assert.ErrorContains(t, ValidateStratumSIMDatasetEnrollment(plan), "do not establish NICo readiness")
	plan.Enrollment = &dataset.Enrollment{ManagedVerified: true, UIVerified: true}
	assert.ErrorContains(t, ValidateStratumSIMDatasetEnrollment(plan), "do not establish NICo readiness")
	plan.Planned = false
	assert.NilError(t, ValidateStratumSIMDatasetEnrollment(plan))
	plan.Enrollment.UIVerified = false
	assert.ErrorContains(t, ValidateStratumSIMDatasetEnrollment(plan), "do not establish NICo readiness")
}

func TestStratumSIMDatasetBaseboardsAreNotReportedAsHosts(t *testing.T) {
	hardware := []StratumSIMDatasetHardware{
		{Label: "tray-a", Type: "vera-rubin-compute-tray", BMCMACs: []string{"aa:bb:cc:dd:ee:01"}, Systems: []StratumSIMDatasetSystem{{URI: "/redfish/v1/Systems/HGX_Baseboard_0", Serial: "a"}}},
		{Label: "tray-b", Type: "vera-rubin-compute-tray", BMCMACs: []string{"aa:bb:cc:dd:ee:01"}, Systems: []StratumSIMDatasetSystem{{URI: "/redfish/v1/Systems/HGX_Baseboard_0", Serial: "b"}}},
	}
	issues := strings.Join(StratumSIMDatasetCompatibility(hardware), "\n")
	assert.Assert(t, strings.Contains(issues, "no UUID"))
	assert.Assert(t, strings.Contains(issues, "no host NICs"))
	assert.Assert(t, strings.Contains(issues, "BMC MAC duplicates"))
}

func TestStratumSIMDatasetInventoryVerificationDoesNotReloadAfterPodLoss(t *testing.T) {
	d, err := ParseStratumSIMDataset([]byte(datasetTestYAML))
	assert.NilError(t, err)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, r.Method, http.MethodGet)
		assert.NilError(t, json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"loaded": false}}))
	}))
	defer server.Close()
	err = NewRemoteClient(nil, "").VerifyStratumSIMDataset(context.Background(), server.URL, *d)
	assert.ErrorContains(t, err, "never restore the H100 profile")
}

func TestStratumSIMDatasetOptionalOperatorFixture(t *testing.T) {
	path := os.Getenv("DANTE_TEST_STRATUMSIM_DATASET")
	if path == "" {
		t.Skip("operator fixture not supplied")
	}
	d, err := ReadStratumSIMDataset(filepath.Dir(path), filepath.Base(path))
	assert.NilError(t, err)
	t.Logf("checked %d equipment records and %d racks; sha256=%s", len(d.Equipment), len(d.Racks), d.SHA256)
	selected, err := SelectStratumSIMDatasetRacks(*d, nil)
	assert.NilError(t, err)
	t.Logf("first rack contains %d physical equipment records", len(selected))
	all, err := SelectStratumSIMDatasetRacks(*d, []string{"*"})
	assert.NilError(t, err)
	explicit, err := SelectStratumSIMDatasetRacks(*d, d.Racks)
	assert.NilError(t, err)
	assert.DeepEqual(t, all, explicit)
	assert.Assert(t, len(all) >= len(selected))
}
