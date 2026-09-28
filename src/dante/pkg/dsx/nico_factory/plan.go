// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
	"net"
	"net/netip"
	"regexp"
	"sort"
	"strings"
)

var dnsLabel = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// ValidateRequest rejects invalid scope before a task opens SSH or issues credentials.
func ValidateRequest(r Request, s stratumsim.Result, planned bool) error {
	if planned && strings.HasPrefix(r.SiteID, "dry-run-") {
		r.SiteID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(r.SiteID)).String()
	}
	return validate(r, s)
}

func validate(r Request, s stratumsim.Result) error {
	if len(r.Name) > 40 || len(r.Namespace) > 40 {
		return fmt.Errorf("fleet owner and namespace names must be at most 40 characters")
	}
	for _, v := range []string{r.Name, r.Namespace, r.CoreDeployment, r.CoreService, r.CoreCASecret, r.CoreConfigMap, r.SiteAgentConfigMap, r.RMSNamespace, r.RMSRelease, s.Namespace, s.Name} {
		if !dnsLabel.MatchString(v) {
			return fmt.Errorf("explicit DNS-safe resource names are required")
		}
	}
	for _, ns := range append([]string{"nico-system", "nico-rest", "default", "kube-system", "rack-manager"}, r.ProtectedNamespaces...) {
		if r.Namespace == ns || r.RMSNamespace == ns {
			return fmt.Errorf("refusing simulator attachment to protected namespace %s", ns)
		}
	}
	if _, e := uuid.Parse(r.SiteID); e != nil {
		return fmt.Errorf("registered simulator site UUID is required")
	}
	if r.RMSNamespace == r.Namespace || r.RMSNamespace == s.Namespace || r.Namespace == s.Namespace || r.ScoutImage == "" || r.NetworkImage == "" || r.TimeoutSeconds < 1 || r.TimeoutSeconds > 7200 {
		return fmt.Errorf("distinct simulator/Core/RMS namespaces, runtime images and a bounded deadline are required")
	}
	b, e := netip.ParsePrefix(r.BMCNetwork)
	h, f := netip.ParsePrefix(r.HostNetwork)
	if e != nil || f != nil || !b.Addr().Is4() || !h.Addr().Is4() || b != b.Masked() || h != h.Masked() || b.Overlaps(h) || b.Bits() < 16 || h.Bits() < 16 || b.Bits() > 28 || h.Bits() > 28 {
		return fmt.Errorf("BMC and host prefixes must be distinct canonical IPv4 /16 through /28 networks")
	}
	if s.EndpointMode != "pod-ports" || len(s.Devices) == 0 {
		return fmt.Errorf("run deploy-stratum-sim with endpoint_mode: pod-ports before connecting the fleet")
	}
	return nil
}
func (c Client) makePlan(ctx context.Context, r Request, s stratumsim.Result) (plan, error) {
	p := plan{Simulator: s}
	if e := validate(r, s); e != nil {
		return p, e
	}
	dataset, e := api.ReadDataset(r.Workspace, r.DatasetFile)
	if e != nil {
		return p, e
	}
	if dataset.SHA256 != s.DatasetSHA256 {
		return p, fmt.Errorf("dataset differs from deployed simulator")
	}
	var raw map[string]any
	if e = json.Unmarshal(dataset.Payload(), &raw); e != nil {
		return p, e
	}
	hostMACs := map[string]string{}
	for _, v := range array(raw["equipment"]) {
		m := obj(v)
		for _, i := range array(m["management_interfaces"]) {
			nic := obj(i)
			if nic["kind"] == "boot" {
				label := str(m["label"])
				if hostMACs[label] != "" {
					return p, fmt.Errorf("multiple boot NICs for %s", label)
				}
				hostMACs[label] = str(nic["mac"])
			}
		}
	}
	// Read all expected collections before any mutation. Credentials remain only
	// in memory and are preserved on updates, never serialized into task results.
	type kind struct{ typ, method, field, serial, update string }
	kinds := []kind{{"vera-rubin-compute-tray", "GetAllExpectedMachines", "expectedMachines", "chassisSerialNumber", "UpdateExpectedMachine"}, {"vera-rubin-nvl-switch-tray", "GetAllExpectedSwitches", "expectedSwitches", "switchSerialNumber", "UpdateExpectedSwitch"}, {"vera-rubin-power-shelf-110kw", "GetAllExpectedPowerShelves", "expectedPowerShelves", "shelfSerialNumber", "UpdateExpectedPowerShelf"}}
	byLabel := map[string]device{}
	for _, k := range kinds {
		got, e := c.RPC(ctx, k.method, map[string]any{})
		if e != nil {
			return p, e
		}
		for _, raw := range array(got[k.field]) {
			m := obj(raw)
			label := str(obj(m["metadata"])["name"])
			mac, e := net.ParseMAC(str(m["bmcMacAddress"]))
			if e != nil {
				return p, fmt.Errorf("invalid expected management MAC")
			}
			if _, ok := byLabel[label]; ok {
				return p, fmt.Errorf("duplicate expected label %s", label)
			}
			byLabel[label] = device{Label: label, Kind: k.typ, MAC: strings.ToLower(mac.String()), Serial: str(m[k.serial]), Current: m, Update: k.update}
		}
	}
	devices := append([]stratumsim.Device(nil), s.Devices...)
	sort.Slice(devices, func(i, j int) bool { return devices[i].Label < devices[j].Label })
	b, _ := netip.ParsePrefix(r.BMCNetwork)
	h, _ := netip.ParsePrefix(r.HostNetwork)
	bi, hi := b.Addr().Next(), h.Addr().Next()
	seen := map[string]bool{}
	for _, endpoint := range devices {
		if endpoint.BMC == nil {
			continue
		}
		d, ok := byLabel[endpoint.Label]
		if !ok || d.Kind != endpoint.Type || d.Serial == "" {
			return p, fmt.Errorf("import matching expected inventory before enrollment: %s", endpoint.Label)
		}
		if len(endpoint.BMC.Ports) != 1 || endpoint.BMC.Ports[0].TargetPort < 1 {
			return p, fmt.Errorf("expected exactly one observed BMC listener for %s", d.Label)
		}
		d.Port = endpoint.BMC.Ports[0].TargetPort
		if !b.Contains(bi.Next()) {
			return p, fmt.Errorf("BMC prefix is too small")
		}
		d.IP = bi.String()
		bi = bi.Next()
		if d.Kind == "vera-rubin-compute-tray" {
			if !h.Contains(hi.Next()) {
				return p, fmt.Errorf("host prefix is too small")
			}
			d.HostIP = hi.String()
			hi = hi.Next()
			d.HostMAC = hostMACs[d.Label]
			hm, e := net.ParseMAC(d.HostMAC)
			if e != nil {
				return p, fmt.Errorf("invalid host MAC for %s", d.Label)
			}
			d.HostMAC = strings.ToLower(hm.String())
		}
		for _, v := range []string{d.MAC, d.Serial, d.HostMAC} {
			if v == "" {
				continue
			}
			if seen[v] {
				return p, fmt.Errorf("duplicate device identity in selected inventory")
			}
			seen[v] = true
		}
		p.Devices = append(p.Devices, d)
	}
	if len(p.Devices) == 0 {
		return p, fmt.Errorf("no supported device BMCs selected")
	}
	// Fingerprint intentionally excludes credentials and ephemeral Pod addresses.
	type identity struct {
		Label, Serial, MAC, IP, HostMAC, HostIP string
		Port                                    int
	}
	ids := []identity{}
	for _, d := range p.Devices {
		ids = append(ids, identity{d.Label, d.Serial, d.MAC, d.IP, d.HostMAC, d.HostIP, d.Port})
	}
	data, _ := json.Marshal(struct {
		Site, Dataset, Namespace, Name, RMSNamespace, RMSRelease string
		IDs                                                      []identity
	}{r.SiteID, s.DatasetSHA256, s.Namespace, s.Name, r.RMSNamespace, r.RMSRelease, ids})
	sum := sha256.Sum256(data)
	p.Fingerprint = hex.EncodeToString(sum[:])
	return p, nil
}
