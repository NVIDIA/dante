// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package report_visualizer

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
)

type rackAddress struct {
	Family  string `json:"family"`
	Address string `json:"address"`
	Prefix  int    `json:"prefix"`
}

type rackInterface struct {
	Name      string        `json:"name"`
	Peer      string        `json:"peer,omitempty"`
	Addresses []rackAddress `json:"addresses"`
}

// WorkshopContainer identifies one authorized component and its observed Incus instance.
type WorkshopContainer struct {
	ID               string          `json:"id"`
	Chassis          string          `json:"chassis"`
	Role             string          `json:"role"`
	Label            string          `json:"label"`
	ModeledBMC       string          `json:"modeledBmc,omitempty"`
	Interfaces       []rackInterface `json:"interfaces"`
	State            string          `json:"state,omitempty"`
	Project          string          `json:"project,omitempty"`
	Instance         string          `json:"instance,omitempty"`
	Host             string          `json:"-"`
	UUID             string          `json:"-"`
	expectedInstance string
	worker           string
	rack             string
}

type rackEquipment struct {
	Chassis string `json:"chassis,omitempty"`
	ID      string `json:"id"`
	Label   string `json:"label"`
	Kind    string `json:"kind"`
	Rack    string `json:"rack,omitempty"`
}

type rackTopology struct {
	Deployment  string              `json:"deployment"`
	Host        string              `json:"host"`
	ExecEnabled bool                `json:"execEnabled"`
	Components  []WorkshopContainer `json:"components"`
	Equipment   []rackEquipment     `json:"equipment"`
}

type equipmentRow struct {
	Label, Name, Type, Container, Parent string
	Enabled                              *bool
	Attachments                          []struct{ Kind, Equipment string }
	Management                           []struct {
		ID, MAC    string
		Assignment struct{ Address string }
	} `json:"management_interfaces"`
}

func (r equipmentRow) bmc() (address, mac string) {
	for _, m := range r.Management {
		if m.ID == "bmc" {
			if ip, err := netip.ParseAddr(m.Assignment.Address); err == nil {
				address = ip.String()
			}
			if hw, err := net.ParseMAC(m.MAC); err == nil && len(hw) == 6 {
				mac = strings.ReplaceAll(hw.String(), ":", "-")
			}
			return address, mac
		}
	}
	return "", ""
}

func port(name, peer string) rackInterface {
	return rackInterface{Name: name, Peer: peer, Addresses: []rackAddress{}}
}

// Topology supplies the initial lesson model without contacting the target host.
func (r *WorkshopRack) Topology() any {
	m, _ := r.model()
	return m
}

func (r *WorkshopRack) model() (rackTopology, error) {
	m := rackTopology{Deployment: r.deployment, Host: r.host, ExecEnabled: r.execEnabled, Components: []WorkshopContainer{}, Equipment: []rackEquipment{}}
	name := r.prepared
	if name == "" {
		name = r.dataset
	} else if _, err := os.Lstat(filepath.Join(r.workspace, name)); errors.Is(err, os.ErrNotExist) {
		name = r.dataset
	}
	doc, err := api.ReadDataset(r.workspace, name)
	if err != nil {
		return m, err
	}
	var equipment struct{ Equipment []equipmentRow }
	if err := json.Unmarshal(doc.Payload(), &equipment); err != nil {
		return m, err
	}
	return r.buildModel(m, equipment.Equipment), nil
}

func (r *WorkshopRack) buildModel(m rackTopology, rows []equipmentRow) rackTopology {
	byLabel := make(map[string]equipmentRow, len(rows))
	for _, row := range rows {
		if row.Enabled == nil || *row.Enabled {
			byLabel[row.Label] = row
		}
	}
	add := func(chassis, role, label, instance, worker, rack, bmc string, ports ...rackInterface) {
		m.Components = append(m.Components, WorkshopContainer{ID: chassis + "/" + role, Chassis: chassis, Role: role, Label: label, Host: r.host, Interfaces: ports, ModeledBMC: bmc, expectedInstance: instance, worker: worker, rack: rack})
	}
	add("dsx-management", "management", "DSX OS Services", "dsx-management", "", "", "", port("tenant0", r.router+" · swp-m0"), port("connectx0", "East–west fabric"))
	torPorts := []rackInterface{port("eth0", "Management"), port("br-site", "Controller network"), port("swp-m0", "dsx-management · tenant0")}
	workers := slices.Clone(r.workers)
	sort.Strings(workers)
	chassis := make(map[string]string)
	for _, row := range rows {
		if _, enabled := byLabel[row.Label]; !enabled {
			continue
		}
		isRack := slices.Contains(r.racks, row.Label)
		if len(r.racks) > 0 && !isRack && !slices.Contains(r.racks, row.Container) {
			continue
		}
		m.Equipment = append(m.Equipment, rackEquipment{ID: row.Label, Label: row.Name, Kind: row.Type, Rack: row.Container})
		bmc, mac := row.bmc()
		switch row.Type {
		case "gb200-compute-tray", "vera-rubin-compute-tray":
			var child equipmentRow
			var matches int
			for _, att := range row.Attachments {
				d := byLabel[att.Equipment]
				if att.Kind == "pcie_card" && d.Type == "bluefield-dpu" && d.Container == row.Container {
					child = d
					matches++
				}
			}
			if matches == 1 {
				if _, seen := chassis[child.Label]; seen {
					chassis[child.Label] = ""
				} else {
					chassis[child.Label] = row.Label
				}
			}
			dpuBMC, dpuMAC := child.bmc()
			worker := ""
			if matches == 1 && mac != "" && dpuMAC != "" {
				worker = "node-" + mac + "-device-" + dpuMAC
			}
			dpuPorts := []rackInterface{port("oob_net0", "Management"), port("hostpf0", row.Label+" · tenant0")}
			for side, nic := range []string{"p0", "p1"} {
				peer := ""
				if index := slices.Index(workers, worker); index >= 0 {
					switchPort := fmt.Sprintf("swp%d%c", index+1, 'a'+side)
					peer = r.router + " · " + switchPort
					torPorts = append(torPorts, port(switchPort, row.Label+" · "+nic))
				}
				dpuPorts = append(dpuPorts, port(nic, peer))
			}
			add(row.Label, "host-os", "Host OS", row.Label+"-host-os", worker, row.Container, "", port("eth0", "Management"), port("tenant0", "BlueField · hostpf0"), port("connectx0", "East–west fabric"))
			add(row.Label, "dpu-os", "BlueField DPU OS", worker, worker, row.Container, "", dpuPorts...)
			add(row.Label, "host-bmc", "Host BMC", row.Label+"-host-bmc", worker, row.Container, bmc, port("eth0", "Incus relay"))
			add(row.Label, "dpu-bmc", "DPU BMC", row.Label+"-dpu-bmc", worker, row.Container, dpuBMC, port("eth0", "Incus relay"))
		case "gb200-nvl-switch-tray", "vera-rubin-nvl-switch-tray":
			add(row.Label, "nvlink-switch-tray", "NVLink switch tray", row.Label, "", row.Container, bmc, port("eth0", "Incus relay"))
		case "gb200-power-shelf-33kw", "vera-rubin-power-shelf-110kw":
			add(row.Label, "power-shelf", "Power shelf", row.Label, "", row.Container, bmc, port("eth0", "Incus relay"))
		}
	}
	for i := range m.Equipment {
		m.Equipment[i].Chassis = chassis[m.Equipment[i].ID]
	}
	add(r.router, "mirage-tor", "Ethernet ToR", r.router, "", "", "", torPorts...)
	return m
}
