// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/tasks"
)

func TestWorkshopExecRequiresLabIdentity(t *testing.T) {
	yes, no := true, false
	var c tasks.WorkflowConfig
	c.Tasks.DeployNico.DeployNicoMicrok8s.DevlabMode = &yes
	c.Tasks.DeployNico.DeployNicoMicrok8s.Management.DeploymentID = "709bef1e-cdbb-4637-9464-504aa902119c"
	c.Tasks.DeployDevlab.Fleet.Name = "workshop"
	c.Tasks.DeployDevlab.Router.Name = "tor"
	c.SSH.IPAddress, c.SSH.Fingerprint = "host.test", "pinned-key"
	c.Global.ExecutionMode = "standard"
	c.Global.DSXWorkshop.AllowContainerExec = &yes
	c.Global.Visualizer.NICoUI.Enabled = &yes
	if NewWorkshopRack(c).ExecEnabled() {
		t.Fatal("shell enabled for a bearer-authenticated lab")
	}
	c.Global.Visualizer.NICoUI.DevelopmentAuth.Enabled = &yes
	if !NewWorkshopRack(c).ExecEnabled() {
		t.Fatal("local lab shell unavailable")
	}
	c.Global.DSXWorkshop.AllowContainerExec = &no
	if NewWorkshopRack(c).ExecEnabled() {
		t.Fatal("shell enabled without opt-in")
	}
	c.Global.DSXWorkshop.AllowContainerExec = &yes
	c.Global.ExecutionMode = "dry-run"
	if NewWorkshopRack(c).ExecEnabled() {
		t.Fatal("shell enabled for dry run")
	}
	c.Global.ExecutionMode = "standard"
	c.SSH.Fingerprint = ""
	if NewWorkshopRack(c).ExecEnabled() {
		t.Fatal("shell enabled for an unpinned SSH host key")
	}
}

func testWorkshopRack(t *testing.T) (*WorkshopRack, []incusInstance) {
	t.Helper()
	r := &WorkshopRack{host: "site-host", deployment: "709bef1e-cdbb-4637-9464-504aa902119c", workspace: t.TempDir(), dataset: "equipment.json", prepared: "prepared.json", pool: "default", fleet: "test-fleet", router: "switch", execEnabled: true}
	r.workers = []string{"node-02-00-00-00-00-01-device-02-00-00-00-00-02"}
	equipment := `{"equipment":[
	{"label":"rack","type":"rack"},{"label":"host-1","type":"gb200-compute-tray","container":"rack","attachments":[{"kind":"pcie_card","equipment":"dpu-1"}],"management_interfaces":[{"id":"bmc","mac":"02:00:00:00:00:01","assignment":{"address":"198.18.0.4"}}]},
	{"label":"dpu-1","type":"bluefield-dpu","container":"rack","management_interfaces":[{"id":"bmc","mac":"02:00:00:00:00:02","assignment":{"address":"198.18.0.1"}}]},
	{"label":"shelf","type":"gb200-power-shelf-33kw","container":"rack"}]}`
	if err := os.WriteFile(filepath.Join(r.workspace, r.dataset), []byte(equipment), 0600); err != nil {
		t.Fatal(err)
	}
	uuid := "d57ab646-c453-470a-b820-09eab6b3f177"
	ctrl := incusInstance{Name: "dsx-management", Type: "container", Project: "default", Status: "Running", Config: map[string]string{"user.dsx.management": "private-value", "volatile.uuid": uuid}, Devices: map[string]map[string]string{"management-state-0": {"type": "disk", "path": "/var/snap/microk8s", "source": "dsx-management-" + r.deployment, "pool": "default"}}}
	digest := sha256.Sum256([]byte(ctrl.Config["user.dsx.management"]))
	tor := incusInstance{Name: "switch", Type: "container", Project: "dsx-os-sim", Status: "Running", Config: map[string]string{"user.dsx.role": "devlab-tor", "user.dsx.router-fleet": "test-fleet", "user.dsx.controller-attachment": hex.EncodeToString(digest[:]), "user.dsx.workshop": "test-fleet", "volatile.uuid": uuid}}
	worker := incusInstance{Name: r.workers[0], Type: "container", Project: "dsx-os-sim", Status: "Running", Config: map[string]string{"user.dsx.role": "dpu-os", "user.dsx.chassis": "host-1", "user.dsx.fleet": "test-fleet", "user.dsx.workshop": "test-fleet", "volatile.uuid": uuid}}
	if err := json.Unmarshal([]byte(`{"network":{"tenant0":{"addresses":[{"family":"inet","address":"198.19.65.1","netmask":"29"},{"family":"inet6","address":"fe80::1","netmask":"64"}]},"tailscale0":{"addresses":[{"family":"inet","address":"100.64.0.123","netmask":"32"}]}}}`), &ctrl.State); err != nil {
		t.Fatal(err)
	}
	return r, []incusInstance{worker, tor, ctrl}
}

func TestWorkshopInventory(t *testing.T) {
	r, rows := testWorkshopRack(t)
	r.racks = []string{"*"}
	model, err := r.model()
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Components) != 7 {
		t.Fatalf("topology: %+v", model.Components)
	}
	live := r.observe(model, rows)
	find := func(s rackSnapshot, id string) WorkshopContainer {
		for _, c := range s.Components {
			if c.ID == id {
				return c
			}
		}
		t.Fatal("missing component", id)
		return WorkshopContainer{}
	}
	controller := find(live, "dsx-management/management")
	if controller.State != "running" || len(controller.Interfaces[0].Addresses) != 2 || controller.Interfaces[0].Addresses[1].Family != "IPv6" {
		t.Fatalf("controller %+v", controller)
	}
	worker := find(live, "host-1/dpu-os")
	if worker.Instance != r.workers[0] || worker.State != "running" || worker.Interfaces[2].Peer != "switch · swp1a" {
		t.Fatalf("worker %+v", worker)
	}
	if c := find(live, "host-1/dpu-bmc"); c.State != "absent" || c.ModeledBMC != "198.18.0.1" {
		t.Fatalf("DPU BMC %+v", c)
	}
	raw, _ := json.Marshal(live)
	for _, private := range []string{"private-value", "volatile.uuid", "user.dsx", "tailscale0", "100.64.0.123"} {
		if strings.Contains(string(raw), private) {
			t.Fatalf("leaked %s", private)
		}
	}
	rows[0].Status = "Stopped"
	model, _ = r.model()
	if c := find(r.observe(model, rows), "host-1/dpu-os"); c.State != "stopped" {
		t.Fatalf("stopped %+v", c)
	}
	duplicate := rows[0]
	duplicate.Name = "unrelated-worker"
	model, _ = r.model()
	if c := find(r.observe(model, append(rows, duplicate)), "host-1/dpu-os"); c.State != "ambiguous" || c.Instance != "" {
		t.Fatalf("ambiguous %+v", c)
	}
	rows[2].Devices["management-state-0"]["source"] = "foreign"
	model, _ = r.model()
	for _, c := range r.observe(model, rows).Components {
		if c.Instance != "" {
			t.Fatalf("resolved foreign rack: %+v", c)
		}
	}
}

func TestWorkshopSelectedRacks(t *testing.T) {
	r, _ := testWorkshopRack(t)
	data := `{"equipment":[
		{"label":"east","type":"rack"},{"label":"west","type":"rack"},
		{"label":"shelf","type":"gb200-power-shelf-33kw","container":"east"},
		{"label":"switch-tray","type":"gb200-nvl-switch-tray","container":"west"}]}`
	if err := os.WriteFile(filepath.Join(r.workspace, r.prepared), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		rack string
		ids  string
	}{
		{"*", "east,west,shelf,switch-tray"},
		{"west", "west,switch-tray"},
	} {
		r.racks = []string{tc.rack}
		model, err := r.model()
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, e := range model.Equipment {
			ids = append(ids, e.ID)
		}
		if strings.Join(ids, ",") != tc.ids {
			t.Errorf("rack %q: got %v, want %s", tc.rack, ids, tc.ids)
		}
	}
}

func TestWorkshopRackCacheAndFreshExec(t *testing.T) {
	r, rows := testWorkshopRack(t)
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	r.list = func() ([]incusInstance, error) {
		n := calls.Add(1)
		if n == 1 {
			close(started)
			<-release
		}
		if n > 1 {
			return nil, errors.New("collector unavailable")
		}
		return rows, nil
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := r.snapshot(context.Background(), false)
			if err != nil || s.Status != "live" {
				t.Errorf("first inventory: %s %v", s.Status, err)
			}
		}()
	}
	<-started
	close(release)
	wg.Wait()
	live, _ := r.snapshot(context.Background(), false)
	if calls.Load() != 1 {
		t.Fatalf("%d bulk reads", calls.Load())
	}
	if _, err := r.ResolveRunning(context.Background(), "another deployment", "host-1/dpu-os"); err == nil || calls.Load() != 1 {
		t.Fatal("accepted foreign deployment")
	}
	if _, err := r.ResolveRunning(context.Background(), r.deployment, "host-1/dpu-os"); err == nil || calls.Load() != 2 {
		t.Fatal("accepted cached or stale target")
	}
	stale, _ := r.snapshot(context.Background(), false)
	if stale.Status != "stale" || live.ObservedAt != stale.ObservedAt || len(stale.Components) != len(live.Components) {
		t.Fatal("lost last known snapshot")
	}
	r.mu.Lock()
	r.last = rackSnapshot{}
	r.validUntil = time.Time{}
	r.mu.Unlock()
	offline, _ := r.snapshot(context.Background(), false)
	if offline.Status != "unavailable" || offline.ObservedAt != "" {
		t.Fatal("invented observation")
	}
}

func TestWorkshopRunningTargetSurvivesLeaseChange(t *testing.T) {
	r, rows := testWorkshopRack(t)
	r.list = func() ([]incusInstance, error) { return rows, nil }
	resolve := func() WorkshopContainer {
		t.Helper()
		c, err := r.ResolveRunning(context.Background(), r.deployment, "host-1/dpu-os")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	before := resolve()
	if len(before.Interfaces[0].Addresses) != 0 {
		t.Fatal("unexpected initial address")
	}
	if err := json.Unmarshal([]byte(`{"network":{"oob_net0":{"addresses":[{"family":"inet","address":"192.0.2.12","netmask":"24"}]}}}`), &rows[0].State); err != nil {
		t.Fatal(err)
	}
	after := resolve()
	if after.Instance != before.Instance || after.UUID != before.UUID || len(after.Interfaces[0].Addresses) != 1 || after.Interfaces[0].Addresses[0].Address != "192.0.2.12" {
		t.Fatalf("lease change: %+v", after)
	}
	rows[0].Status = "Stopped"
	if _, err := r.ResolveRunning(context.Background(), r.deployment, "host-1/dpu-os"); err == nil {
		t.Fatal("resolved stopped worker")
	}
}
