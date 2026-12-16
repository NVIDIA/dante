// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	mgmt "github.com/nvidia/dante/src/dante/pkg/dsx/devlab/management/types"
	devlabTypes "github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	dssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
)

type incusInstance struct {
	Name, Type, Status, Project string
	Config                      map[string]string
	Devices                     map[string]map[string]string
	State                       struct {
		Network map[string]struct {
			Addresses []struct{ Family, Address, Netmask string }
		}
	}
}

type rackSnapshot struct {
	rackTopology
	Status     string `json:"status"`
	ObservedAt string `json:"observedAt,omitempty"`
}

type rackCollection struct {
	done   chan struct{}
	result rackSnapshot
}

// WorkshopRack is scoped to this runner's configured SSH target and management deployment.
// All requests for this deployment share one bounded Incus list and its sanitized result.
type WorkshopRack struct {
	host, deployment, pool, workspace, dataset, prepared, fleet, router string
	switches                                                            []devlabTypes.EthernetSwitch
	racks, workers                                                      []string
	execEnabled                                                         bool
	connect                                                             func() (dssh.Client, func(), error)
	list                                                                func() ([]incusInstance, error)
	mu                                                                  sync.Mutex
	last                                                                rackSnapshot
	validUntil                                                          time.Time
	flight                                                              *rackCollection
}

func NewWorkshopRack(c tasks.WorkflowConfig) *WorkshopRack {
	stage := c.Tasks.DeployNico.DeployNicoMicrok8s
	devlab := c.Tasks.DeployDevlab
	if stage.DevlabMode == nil || !*stage.DevlabMode || !mgmt.UUIDPattern.MatchString(stage.Management.DeploymentID) || devlab.Fleet.Name == "" || devlab.Router.Name == "" {
		return nil
	}
	inventory := c.Tasks.SetEquipmentInventory
	r := &WorkshopRack{host: c.SSH.IPAddress, deployment: stage.Management.DeploymentID, pool: stage.Management.Pool, workspace: c.Global.WorkspaceDir, dataset: inventory.DatasetFile, prepared: inventory.OutputDataset,
		fleet: devlab.Fleet.Name, router: devlab.Router.Name, workers: slices.Clone(devlab.Router.Workers), switches: devlab.Router.Switches, racks: slices.Clone(inventory.Racks)}
	trusted := c.Global.ExecutionMode == "standard" && c.SSH.Fingerprint != "" && c.SSH.IPAddress != ""
	ui := NormalizeNICoUIConfig(c.Global.Visualizer.NICoUI)
	localLab := !*ui.Enabled || *ui.DevelopmentAuth.Enabled
	r.execEnabled = trusted && localLab && c.Global.DSXWorkshop.AllowContainerExec != nil && *c.Global.DSXWorkshop.AllowContainerExec
	r.connect = func() (dssh.Client, func(), error) {
		if !trusted {
			return nil, func() {}, errors.New("rack requires a live target and a pinned SSH host key")
		}
		return connection.Connect(c.SSH, c.Global.WorkspaceDir, "workshop-rack")
	}
	r.list = func() ([]incusInstance, error) {
		client, closeClient, err := r.connect()
		if err != nil {
			return nil, err
		}
		defer closeClient()
		if client == nil {
			return nil, errors.New("rack target is offline")
		}
		raw, err := dssh.CombinedOutputTimeout(client, "sudo -n incus list --all-projects type=container --format=json", 12*time.Second)
		if err != nil {
			return nil, err
		}
		var rows []incusInstance
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, err
		}
		if rows == nil {
			return nil, errors.New("invalid Incus list")
		}
		return rows, nil
	}
	return r
}

// ExecEnabled controls both the advertised shell capability and its route registration.
func (r *WorkshopRack) ExecEnabled() bool { return r.execEnabled }

func (r *WorkshopRack) ownsController(n incusInstance) bool {
	volume := n.Devices["management-state-0"]
	return n.Type == "container" && n.Project == "default" && n.Name == "dsx-management" &&
		n.Config["user.dsx.management"] != "" && volume["type"] == "disk" && volume["path"] == "/var/snap/microk8s" &&
		volume["source"] == "dsx-management-"+r.deployment && volume["pool"] == r.pool
}

func (r *WorkshopRack) observe(m rackTopology, rows []incusInstance) rackSnapshot {
	// Bind the fleet project to this controller's physical ToR attachment. A
	// different deployment with identically named equipment cannot become a target.
	controllerToken := ""
	controllers := 0
	for _, n := range rows {
		if r.ownsController(n) {
			controllerToken = n.Config["user.dsx.management"]
			controllers++
		}
	}
	digest := sha256.Sum256([]byte(controllerToken))
	attachment := hex.EncodeToString(digest[:])
	project := ""
	routers := 0
	for _, n := range rows {
		if controllers == 1 && n.Type == "container" && (n.Project == "default" || n.Project == "dsx-os-sim") &&
			n.Name == r.router && n.Config["user.dsx.role"] == "devlab-tor" && n.Config["user.dsx.router-fleet"] == r.fleet &&
			n.Config["user.dsx.controller-attachment"] == attachment {
			project = n.Project
			routers++
		}
	}
	for i := range m.Components {
		c := &m.Components[i]
		c.State = "absent"
		var candidates []incusInstance
		for _, n := range rows {
			if c.Role == "management" {
				if r.ownsController(n) {
					candidates = append(candidates, n)
				}
				continue
			}
			cfg := n.Config
			if routers != 1 || n.Project != project || n.Type != "container" || cfg["user.dsx.role"] != c.Role || cfg["user.dsx.workshop"] != r.fleet {
				continue
			}
			switch c.Role {
			case "devlab-tor":
				if n.Name != c.expectedInstance || cfg["user.dsx.router-fleet"] != r.fleet ||
					(n.Name == r.router && cfg["user.dsx.controller-attachment"] != attachment) ||
					(n.Name != r.router && (cfg["user.dsx.equipment"] != c.Chassis || cfg["user.dsx.rack"] != c.rack)) {
					continue
				}
			case "power-shelf", "nvlink-switch-tray":
				if cfg["user.dsx.fleet"] != r.fleet || cfg["user.dsx.equipment"] != c.Chassis || cfg["user.dsx.rack"] != c.rack {
					continue
				}
			default:
				if c.slot != "" && cfg["user.dsx.worker"] != c.worker {
					continue
				}
				if cfg["user.dsx.fleet"] != r.fleet || cfg["user.dsx.chassis"] != c.Chassis {
					continue
				}
			}
			candidates = append(candidates, n)
		}
		if len(candidates) == 0 {
			continue
		}
		n := candidates[0]
		if len(candidates) != 1 || c.expectedInstance != n.Name || !mgmt.UUIDPattern.MatchString(n.Config["volatile.uuid"]) {
			c.State = "ambiguous"
			continue
		}
		if c.worker != "" && (!slices.Contains(r.workers, c.worker) || (c.Role != "dpu-os" && n.Config["user.dsx.worker"] != c.worker)) {
			c.State = "ambiguous"
			continue
		}
		if (c.Role == "host-os" || c.Role == "host-bmc" || c.Role == "dpu-bmc") && c.worker == "" {
			c.State = "ambiguous"
			continue
		}
		c.Project, c.Instance, c.UUID = n.Project, n.Name, n.Config["volatile.uuid"]
		switch strings.ToLower(n.Status) {
		case "running":
			c.State = "running"
		case "stopped":
			c.State = "stopped"
		default:
			c.State = "unavailable"
		}
		if c.State != "running" {
			continue
		}
		for i := range c.Interfaces {
			p := &c.Interfaces[i]
			for _, a := range n.State.Network[p.Name].Addresses {
				ip, err := netip.ParseAddr(a.Address)
				if err != nil || ip.IsLoopback() {
					continue
				}
				family := "IPv4"
				if ip.Is6() {
					family = "IPv6"
				}
				if (family == "IPv4" && a.Family != "inet") || (family == "IPv6" && a.Family != "inet6") {
					continue
				}
				prefix, err := strconv.Atoi(a.Netmask)
				if err != nil || prefix < 0 || prefix > ip.BitLen() {
					continue
				}
				p.Addresses = append(p.Addresses, rackAddress{family, ip.String(), prefix})
			}
		}
	}
	return rackSnapshot{rackTopology: m, Status: "live", ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)}
}

func (r *WorkshopRack) collect(f *rackCollection) {
	model, err := r.model()
	var rows []incusInstance
	if err == nil {
		rows, err = r.list()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil {
		r.last = r.observe(model, rows)
	} else if r.last.ObservedAt != "" {
		r.last.Status = "stale"
	} else {
		for i := range model.Components {
			model.Components[i].State = "unavailable"
		}
		r.last = rackSnapshot{rackTopology: model, Status: "unavailable"}
	}
	f.result = r.last
	r.validUntil = time.Now().Add(5 * time.Second)
	r.flight = nil
	close(f.done)
}

func (r *WorkshopRack) snapshot(ctx context.Context, fresh bool) (rackSnapshot, error) {
	r.mu.Lock()
	if !fresh && time.Now().Before(r.validUntil) {
		res := r.last
		r.mu.Unlock()
		return res, nil
	}
	f := r.flight
	if f == nil {
		f = &rackCollection{done: make(chan struct{})}
		r.flight = f
		go r.collect(f)
	}
	r.mu.Unlock()
	select {
	case <-ctx.Done():
		return rackSnapshot{}, ctx.Err()
	case <-f.done:
		return f.result, nil
	}
}

func (r *WorkshopRack) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if req.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", 405)
		return
	}
	if req.URL.Path != "/api/workshop/containers" {
		http.NotFound(w, req)
		return
	}
	s, err := r.snapshot(req.Context(), false)
	if err != nil {
		http.Error(w, "Rack inventory unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_ = json.NewEncoder(w).Encode(s)
}

func (r *WorkshopRack) ResolveRunning(ctx context.Context, deployment, id string) (WorkshopContainer, error) {
	if !r.execEnabled || deployment != r.deployment || id == "" {
		return WorkshopContainer{}, errors.New("workshop target unavailable")
	}
	s, err := r.snapshot(ctx, true)
	if err != nil || s.Status != "live" {
		return WorkshopContainer{}, errors.New("cannot verify live container state")
	}
	for _, c := range s.Components {
		if c.ID == id {
			if c.State != "running" {
				return WorkshopContainer{}, fmt.Errorf("container is %s", c.State)
			}
			return c, nil
		}
	}
	return WorkshopContainer{}, errors.New("unknown workshop component")
}
