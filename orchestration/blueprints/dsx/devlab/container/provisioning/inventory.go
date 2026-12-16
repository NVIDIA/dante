// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func syntheticMAC(role, label string) string {
	h := sha256.Sum256([]byte(role + ":" + label))
	return net.HardwareAddr([]byte{2, h[0], h[1], h[2], h[3], h[4]}).String()
}
func privateOutput(workspace, name string, data []byte) error {
	if filepath.Base(name) != name || name == "." || name == "" {
		return fmt.Errorf("generated filenames must be simple workspace filenames")
	}
	root, e := os.OpenRoot(workspace)
	if e != nil {
		return e
	}
	defer root.Close()
	if info, e := root.Lstat(name); e == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return fmt.Errorf("existing prepared output must be a private regular file")
		}
	}
	if old, e := root.ReadFile(name); e == nil {
		if !bytes.Equal(old, data) {
			return fmt.Errorf("prepared %s differs; choose new output names to avoid changing enrolled identities", name)
		}
		return nil
	} else if !os.IsNotExist(e) {
		return e
	}
	f, e := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	_, e = f.Write(data)
	if e != nil {
		return e
	}
	return f.Sync()
}

// PrepareInventory declares deterministic simulation identities explicitly in
// the source model before NICo sees them. No observed hardware is invented.
func PrepareInventory(r factorytypes.InventoryRequest, dry bool) (factorytypes.InventoryResult, error) {
	if r.RackProfileID == "" {
		r.RackProfileID = "VRNVL72_DS9"
	}
	result := factorytypes.InventoryResult{DatasetFile: r.OutputDataset, InventoryFile: r.OutputInventory, Planned: dry}
	for _, name := range []string{r.OutputDataset, r.OutputInventory} {
		if filepath.Base(name) != name || name == "." || name == "" {
			return result, fmt.Errorf("generated filenames must be simple workspace filenames")
		}
	}
	if r.OutputDataset == r.OutputInventory {
		return result, fmt.Errorf("dataset and inventory require distinct output files")
	}
	if r.BMCUsername == "" || r.BMCPassword == "" {
		return result, fmt.Errorf("explicit factory BMC credentials are required")
	}
	if r.AdminNetwork == "" {
		r.AdminNetwork = "10.224.0.0/20"
	}
	if r.DPUOSNetwork == "" {
		r.DPUOSNetwork = "198.20.0.0/20"
	}
	if !networkPrefixesDisjoint(r.BMCNetwork, r.HostNetwork, r.AdminNetwork, r.DPUOSNetwork) {
		return result, fmt.Errorf("distinct BMC, host, Admin and DPU OS prefixes are required")
	}
	b, e := netip.ParsePrefix(r.BMCNetwork)
	h, f := netip.ParsePrefix(r.HostNetwork)
	if e != nil || f != nil || !b.Addr().Is4() || !h.Addr().Is4() || b.Overlaps(h) || b.Bits() < 16 || h.Bits() < 16 || b.Bits() > 28 || h.Bits() > 28 {
		return result, fmt.Errorf("distinct IPv4 /16 through /28 prefixes required")
	}
	dataset, e := api.ReadDataset(r.Workspace, r.DatasetFile)
	if e != nil {
		return result, e
	}
	racks := r.Racks
	if len(racks) == 0 {
		racks = []string{"*"}
	}
	selection, e := api.SelectRacks(dataset, racks)
	if e != nil {
		return result, e
	}
	selected := map[string]bool{}
	for _, v := range selection {
		selected[v.Label] = true
	}
	var doc map[string]any
	if json.Unmarshal(dataset.Payload(), &doc) != nil {
		return result, fmt.Errorf("invalid dataset payload")
	}
	metadata := obj(doc["metadata"])
	metadata["description"] = strings.Split(str(metadata["description"]), "\nDANTE dataset sha256:")[0]
	doc["metadata"] = metadata
	equipment := array(doc["equipment"])
	sort.Slice(equipment, func(i, j int) bool { return str(obj(equipment[i])["label"]) < str(obj(equipment[j])["label"]) })
	if r.Authored != nil && *r.Authored {
		return authoredInventory(r, dataset, selection, equipment, selected, result, dry)
	}
	usedPorts := map[int]bool{}
	var collectPorts func(any)
	collectPorts = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for key, value := range x {
				if key == "port" || strings.HasSuffix(key, "_port") {
					if n, ok := value.(float64); ok {
						usedPorts[int(n)] = true
					}
				}
				collectPorts(value)
			}
		case []any:
			for _, item := range x {
				collectPorts(item)
			}
		}
	}
	collectPorts(equipment)
	nextPort := 24000
	records := []nico.ExpectedResourceSpec{}
	bi := b.Addr().Next()
	sourceOffset := 1
	seen := map[string]bool{}
	switchOrdinal := 0
	for _, raw := range equipment {
		v := obj(raw)
		label, typ := str(v["label"]), str(v["type"])
		if !selected[label] {
			continue
		}
		if typ == "vera-rubin-nvl72-rack" || typ == "gb200-nvl72-rack" {
			records = append(records, nico.ExpectedResourceSpec{Kind: nico.ExpectedRackResource, RackID: label, Desired: map[string]any{"name": label, "rackProfileId": r.RackProfileID}})
			continue
		}
		kind := nico.ExpectedResourceKind("")
		serialField := ""
		switch typ {
		case "vera-rubin-compute-tray", "gb200-compute-tray", "bluefield-dpu":
			kind = nico.ExpectedMachineResource
			serialField = "chassisSerialNumber"
		case "vera-rubin-nvl-switch-tray", "gb200-nvl-switch-tray":
			kind = nico.ExpectedSwitchResource
			serialField = "switchSerialNumber"
		case "vera-rubin-power-shelf-110kw", "gb200-power-shelf-33kw":
			kind = nico.ExpectedPowerShelfResource
			serialField = "shelfSerialNumber"
		default:
			continue
		}
		// Keep the upper half for switch OS addresses, allocated from the end.
		bmcLimit := uint32(1) << (31 - b.Bits())
		baseBytes, currentBytes := b.Addr().As4(), bi.As4()
		addressNumber := func(v [4]byte) uint32 { return uint32(v[0])<<24 | uint32(v[1])<<16 | uint32(v[2])<<8 | uint32(v[3]) }
		if !b.Contains(bi.Next()) || addressNumber(currentBytes)-addressNumber(baseBytes) >= bmcLimit {
			return result, fmt.Errorf("BMC prefix too small for selected inventory")
		}
		interfaces := array(v["management_interfaces"])
		mac := syntheticMAC("bmc", label)
		for _, i := range interfaces {
			if obj(i)["kind"] == "bmc" {
				mac = str(obj(i)["mac"])
			}
		}
		parsed, e := net.ParseMAC(mac)
		if e != nil {
			return result, fmt.Errorf("invalid declared BMC MAC for %s", label)
		}
		mac = strings.ToLower(parsed.String())
		if seen[mac] {
			return result, fmt.Errorf("duplicate declared MAC")
		}
		seen[mac] = true
		bmc := map[string]any{"id": "bmc", "kind": "bmc", "network": "dante-factory-bmc", "mac": mac, "assignment": map[string]any{"type": "static", "address": bi.String(), "prefix": b.Bits()}}
		bi = bi.Next()
		// Refuse unsupported preexisting network topology rather than rewriting it.
		for _, i := range interfaces {
			if k := str(obj(i)["kind"]); k != "bmc" && k != "boot" && k != "nvos" {
				return result, fmt.Errorf("unsupported management interface in %s", label)
			}
		}
		next := []any{bmc}
		if kind == nico.ExpectedMachineResource {
			hostMAC := syntheticMAC("host", label)
			for _, i := range interfaces {
				if obj(i)["kind"] == "boot" {
					hostMAC = str(obj(i)["mac"])
				}
			}
			parsed, e := net.ParseMAC(hostMAC)
			if e != nil {
				return result, fmt.Errorf("invalid boot MAC")
			}
			hostMAC = strings.ToLower(parsed.String())
			selectedPrefix, _ := netip.ParsePrefix(sourcePrefix(typ, len(array(v["attachments"])) > 0, r.HostNetwork, r.AdminNetwork, r.DPUOSNetwork))
			sourceIP := selectedPrefix.Addr()
			offset := sourceOffset
			if typ != "bluefield-dpu" && len(array(v["attachments"])) > 0 {
				offset += 2
			} // Reserve Admin network/gateway addresses.
			for i := 0; i < offset; i++ {
				sourceIP = sourceIP.Next()
			}
			if seen[hostMAC] || !selectedPrefix.Contains(sourceIP.Next()) {
				return result, fmt.Errorf("duplicate host identity or exhausted host prefix")
			}
			seen[hostMAC] = true
			sourceNetwork := "dante-factory-host"
			if typ == "bluefield-dpu" {
				sourceNetwork = "dante-factory-dpu"
			} else if len(array(v["attachments"])) > 0 {
				sourceNetwork = "dante-factory-admin"
			}
			bootNIC := map[string]any{"id": "host", "kind": "boot", "network": sourceNetwork, "mac": hostMAC, "assignment": map[string]any{"type": "static", "address": sourceIP.String(), "prefix": selectedPrefix.Bits()}}
			if typ == "bluefield-dpu" {
				for _, prior := range interfaces {
					if obj(prior)["kind"] == "boot" {
						bootNIC["pxe"] = obj(prior)["pxe"]
					}
				}
				prepareDPUHTTPBoot(v, bootNIC)
			}
			next = append(next, bootNIC)
			sourceOffset++
		}
		serial := ""
		protocols := array(v["protocols"])
		if kind == nico.ExpectedPowerShelfResource && len(protocols) == 0 {
			for usedPorts[nextPort] && nextPort < 65536 {
				nextPort++
			}
			if nextPort > 65535 {
				return result, fmt.Errorf("no free power-shelf listener port")
			}
			protocols = []any{map[string]any{"type": "Redfish", "address": "0.0.0.0", "port": nextPort}}
			usedPorts[nextPort] = true
			nextPort++
			v["protocols"] = protocols
		}
		for _, raw := range protocols {
			pr := obj(raw)
			if strings.EqualFold(str(pr["type"]), "NVOS") {
				pr["management_interface"] = "nvos"
				pr["endpoint_mode"] = "port_map"
			}
			if strings.EqualFold(str(pr["type"]), "Redfish") {
				serial = str(pr["serial_number"])
				if serial == "" {
					hash := sha256.Sum256([]byte("chassis:" + label))
					serial = fmt.Sprintf("DANTE-SIM-%X", hash[:8])
				}
				delete(pr, "serial_number")
				pr["management_interface"] = "bmc"
				pr["endpoint_mode"] = "port_map"
			}
		}
		if serial == "" {
			return result, fmt.Errorf("%s has no explicit Redfish protocol", label)
		}

		identityKind, resourceID := "system", "HGX_Baseboard_0"
		if typ == "bluefield-dpu" {
			resourceID = "Bluefield"
		}
		if kind == nico.ExpectedSwitchResource {
			resourceID = "GBNvlinkSwitch_0"
		}
		if kind == nico.ExpectedPowerShelfResource {
			identityKind, resourceID = "chassis", "PowerShelf_0"
		}
		identities := array(v["hardware_identity"])
		foundIdentity := false
		for _, rawIdentity := range identities {
			identity := obj(rawIdentity)
			if identity["kind"] == identityKind && identity["resource_id"] == resourceID {
				declared := str(identity["serial_number"])
				if declared == "" {
					return result, fmt.Errorf("%s has an empty declared hardware serial", label)
				}
				serial, foundIdentity = declared, true
			}
		}
		if !foundIdentity {
			identities = append(identities, map[string]any{"kind": identityKind, "resource_id": resourceID, "serial_number": serial})
		}
		if len(identities) > 0 {
			v["hardware_identity"] = identities
		} else {
			delete(v, "hardware_identity")
		}
		if dmi := obj(v["dmi"]); len(dmi) > 0 && str(dmi["product_serial"]) == "" && str(dmi["board_serial"]) == "" && str(dmi["chassis_serial"]) == "" {
			dmi["product_serial"] = serial
		}
		desired := map[string]any{"name": label, serialField: serial, "rackId": str(v["container"])}
		credentials := &nico.ExpectedResourceCredentials{DefaultBMCUsername: r.BMCUsername, DefaultBMCPassword: r.BMCPassword}
		if kind == nico.ExpectedSwitchResource {
			next, e = prepareNVOS(v, interfaces, next, desired, usedPorts, r, b, switchOrdinal)
			if e != nil {
				return result, e
			}
			switchOrdinal++
			nvosMAC := str(obj(next[len(next)-1])["mac"])
			if seen[nvosMAC] {
				return result, fmt.Errorf("duplicate NVOS identity")
			}
			seen[nvosMAC] = true
			credentials.NvOSUsername = r.NVOSUsername
			credentials.NvOSPassword = r.NVOSPassword
		}
		v["management_interfaces"] = next
		if typ != "bluefield-dpu" {
			records = append(records, nico.ExpectedResourceSpec{Kind: kind, ManagementMAC: mac, Desired: desired, CreateCredentials: credentials})
		}
	}
	if e := prepareGB200HostBoot(equipment, selected); e != nil {
		return result, e
	}
	if e := attachExpectedDPUs(equipment, selected, records, r.RESTInterfaceDeclarations != nil && *r.RESTInterfaceDeclarations); e != nil {
		return result, e
	}
	if len(records) == 0 {
		return result, fmt.Errorf("no supported VR rack inventory selected")
	}
	doc["equipment"] = equipment
	networks := array(doc["management_networks"])
	for _, n := range networks {
		if label := str(obj(n)["label"]); strings.HasPrefix(label, "dante-factory-") {
			return result, fmt.Errorf("input already contains prepared factory networks; use original source dataset")
		}
	}
	doc["management_networks"] = append(networks, map[string]any{"label": "dante-factory-bmc", "family": "ipv4", "cidr": r.BMCNetwork}, map[string]any{"label": "dante-factory-host", "family": "ipv4", "cidr": r.HostNetwork}, map[string]any{"label": "dante-factory-admin", "family": "ipv4", "cidr": r.AdminNetwork}, map[string]any{"label": "dante-factory-dpu", "family": "ipv4", "cidr": r.DPUOSNetwork})
	for _, raw := range array(doc["management_networks"]) {
		n := obj(raw)
		if n["label"] == "dante-factory-dpu" {
			n["dhcp_service"] = map[string]any{"type": "internal"}
		}
	}
	if _, e := equipmentFabric(equipment, selected, r.BMCNetwork, r.HostNetwork, r.AdminNetwork, r.DPUOSNetwork); e != nil {
		return result, e
	}
	out, e := json.MarshalIndent(doc, "", "  ")
	if e != nil {
		return result, e
	}
	if _, e = api.ParseDataset(out); e != nil {
		return result, e
	}
	inventory, _ := json.MarshalIndent(records, "", "  ")
	result.Records = len(records)
	if !dry {
		if e = privateOutput(r.Workspace, r.OutputDataset, out); e != nil {
			return result, e
		}
		if e = privateOutput(r.Workspace, r.OutputInventory, inventory); e != nil {
			return result, e
		}
	}
	return result, nil
}
