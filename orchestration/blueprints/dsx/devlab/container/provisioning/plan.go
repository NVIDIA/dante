// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	simruntime "github.com/nvidia/dante/src/dante/pkg/dsx/simulatorruntime"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strings"
)

var errExpectedInventoryPending = errors.New("waiting for Day 0 Expected inventory declarations")

var dnsLabel = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// ValidateRequest rejects invalid scope before a task opens SSH or issues credentials.
func ValidateRequest(r Request, s stratumsim.Result, planned bool) error {
	if planned && strings.HasPrefix(r.SiteID, "dry-run-") {
		r.SiteID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(r.SiteID)).String()
	}
	return validate(r, s)
}

func validate(r Request, s stratumsim.Result) error {
	if r.DPFServiceProfile != "" && (r.DPFServiceProfile != spark2Registration || slices.Contains(r.ProtectedNamespaces, registrationNamespace)) {
		return fmt.Errorf("dpf_service_profile must select spark2-registration with access to %s", registrationNamespace)
	}
	if r.DevlabImage != "" && (r.DPUAgentImage == "" || r.GoScoutImage == "" || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]*@sha256:[0-9a-f]{64}$`).MatchString(r.DevlabImage)) {
		return fmt.Errorf("devlab_image requires an immutable image digest and both Go agent identities")
	}
	if r.HostScoutRuntimeImage != "" && (r.GoScoutImage == "" || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]*@sha256:[0-9a-f]{64}$`).MatchString(r.HostScoutRuntimeImage)) {
		return fmt.Errorf("host_scout_runtime_image requires Go Scout mode and an immutable image digest")
	}
	if r.DPUAgentImage != "" && (r.GoScoutImage == "" || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]*@sha256:[0-9a-f]{64}$`).MatchString(r.DPUAgentImage)) {
		return fmt.Errorf("dpu_agent_image requires a digest and a Go host Scout")
	}
	if r.CompatibilityProxyImage != "" && (r.GoScoutImage == "" || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]*@sha256:[0-9a-f]{64}$`).MatchString(r.CompatibilityProxyImage)) {
		return fmt.Errorf("compatibility_proxy_image requires Go Scout mode and an immutable image digest")
	}
	if r.NMXCHelloMinor != 0 && (r.GoScoutImage == "" || (r.NMXCHelloMinor != 4 && r.NMXCHelloMinor != 5 && r.NMXCHelloMinor != 20)) {
		return fmt.Errorf("NMX-C Hello translation requires Go compatibility mode and a supported explicit minor")
	}

	if r.GoScoutImage != "" && (!regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]*@sha256:[0-9a-f]{64}$`).MatchString(r.GoScoutImage) || r.ValidationCatalogTag == "" || r.HardwareBootReceiptSecret != "" || r.GoScoutWorkers < 1 || r.GoScoutWorkers > 128) {
		return fmt.Errorf("Go Scout requires a validation catalog tag, 1 to 128 workers, and uses native lifecycle history instead of boot receipt extensions")
	}

	if err := simruntime.Validate(r.RuntimeBinary); err != nil {
		return err
	}
	if r.ValidationCatalogTag != "" && (len(r.ValidationCatalogTag) > 63 || !dnsLabel.MatchString(r.ValidationCatalogTag)) {
		return fmt.Errorf("validation_catalog_tag must be a DNS-safe tag of at most 63 characters")
	}
	if r.HardwareBootReceiptSecret != "" && (len(r.HardwareBootReceiptSecret) > 63 || !dnsLabel.MatchString(r.HardwareBootReceiptSecret)) {
		return fmt.Errorf("hardware_boot_receipt_secret must be a Kubernetes Secret name")
	}
	r = sourceNetworkDefaults(r)
	if !networkPrefixesDisjoint(r.BMCNetwork, r.HostNetwork, r.AdminNetwork, r.DPUOSNetwork) {
		return fmt.Errorf("distinct BMC, host, Admin and DPU OS prefixes are required")
	}
	if r.ReconcileFactoryCredentials != nil && *r.ReconcileFactoryCredentials && (r.FactoryBMCUsername == "" || r.FactoryBMCPassword == "") {
		return fmt.Errorf("simulator factory credential reconciliation requires explicit credentials")
	}
	if r.ExploreMode != "" && r.ExploreMode != "nv-redfish" && r.ExploreMode != "libredfish" {
		return fmt.Errorf("explore_mode must be nv-redfish or libredfish")
	}
	if len(r.Name) > 40 || len(r.Namespace) > 40 {
		return fmt.Errorf("fleet owner and namespace names must be at most 40 characters")
	}
	names := []string{r.Name, r.Namespace, r.CoreDeployment, r.CoreService, r.CoreCASecret, r.CoreConfigMap, r.SiteAgentConfigMap, r.RMSNamespace, r.RMSRelease}
	if s.EndpointMode != "static" {
		names = append(names, s.Namespace, s.Name)
	}
	for _, v := range names {
		if !dnsLabel.MatchString(v) {
			return fmt.Errorf("explicit DNS-safe resource names are required")
		}
	}
	protected := []string{"nico-rest", "default", "kube-system"}
	if r.SharedSiteAgentNamespace == "" {
		protected = append(protected, "nico-system", "rack-manager")
	} else if !dnsLabel.MatchString(r.SharedSiteAgentNamespace) || r.DPUAgentImage == "" || r.GoScoutImage == "" {
		return fmt.Errorf("shared sites require a named site-agent namespace and fleet-wide Go Scout and DPU images")
	}
	for _, ns := range append(protected, r.ProtectedNamespaces...) {
		if r.Namespace == ns || r.RMSNamespace == ns {
			return fmt.Errorf("refusing simulator attachment to protected namespace %s", ns)
		}
	}
	if _, e := uuid.Parse(r.SiteID); e != nil {
		return fmt.Errorf("registered simulator site UUID is required")
	}
	if r.RMSNamespace == r.Namespace || r.RMSNamespace == s.Namespace || r.Namespace == s.Namespace || (r.ScoutImage == "" && r.GoScoutImage == "") || r.NetworkImage == "" || r.TimeoutSeconds < 1 || r.TimeoutSeconds > 7200 {
		return fmt.Errorf("distinct simulator/Core/RMS namespaces, runtime images and a bounded deadline are required")
	}
	b, e := netip.ParsePrefix(r.BMCNetwork)
	h, f := netip.ParsePrefix(r.HostNetwork)
	if e != nil || f != nil || !b.Addr().Is4() || !h.Addr().Is4() || b != b.Masked() || h != h.Masked() || b.Overlaps(h) || b.Bits() < 16 || h.Bits() < 16 || b.Bits() > 28 || h.Bits() > 28 {
		return fmt.Errorf("BMC and host prefixes must be distinct canonical IPv4 /16 through /28 networks")
	}
	if s.EndpointMode == "metadata" || s.EndpointMode == "static" {
		if r.InitializeFromEquipment == nil || !*r.InitializeFromEquipment || len(s.Devices) == 0 {
			return fmt.Errorf("metadata handoff requires initialized equipment and an observed inventory")
		}
	} else if s.EndpointMode != "pod-ports" || len(s.Devices) == 0 {
		return fmt.Errorf("run deploy-stratum-sim with endpoint_mode: pod-ports before connecting the fleet")
	}
	return nil
}
func (c Client) makePlan(ctx context.Context, r Request, s stratumsim.Result) (plan, error) {
	r = sourceNetworkDefaults(r)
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
	selected := map[string]bool{}
	for _, d := range s.Devices {
		selected[d.Label] = true
	}
	p.Fabric, e = equipmentFabric(array(raw["equipment"]), selected, r.BMCNetwork, r.HostNetwork, r.AdminNetwork, r.DPUOSNetwork)
	if e != nil {
		return p, e
	}
	declared := map[string]map[string]any{}
	parents := map[string]string{}
	for _, v := range array(raw["equipment"]) {
		m := obj(v)
		label := str(m["label"])
		declared[label] = m
		for _, rawAttachment := range array(m["attachments"]) {
			a := obj(rawAttachment)
			child := str(a["equipment"])
			if a["kind"] != "pcie_card" || parents[child] != "" {
				return p, fmt.Errorf("invalid or shared DPU attachment")
			}
			parents[child] = label
		}
	}
	// Read all expected collections before any mutation. Credentials remain only
	// in memory and are preserved on updates, never serialized into task results.
	sharedLabels, sharedMACs, sharedSerials := map[string]bool{}, map[string]bool{}, map[string]bool{}
	if r.SharedSiteAgentNamespace != "" {
		for _, endpoint := range s.Devices {
			if endpoint.BMC == nil {
				continue
			}
			model := declared[endpoint.Label]
			mac, _ := interfaceIdentity(model, "bmc")
			sharedLabels[endpoint.Label] = true
			sharedMACs[strings.ToLower(mac)] = true
			sharedSerials[equipmentSerial(model)] = true
		}
		delete(sharedMACs, "")
		delete(sharedSerials, "")
	}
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
			if r.SharedSiteAgentNamespace != "" && !sharedLabels[label] {
				if sharedMACs[mac.String()] || sharedSerials[str(m[k.serial])] {
					return p, fmt.Errorf("workshop device identity is already declared by unrelated equipment")
				}
				continue
			}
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

	seen := map[string]bool{}
	for _, endpoint := range devices {
		if endpoint.BMC == nil {
			continue
		}
		d, ok := byLabel[endpoint.Label]
		if endpoint.Type == "bluefield-dpu" {
			parent, exists := byLabel[parents[endpoint.Label]]
			if !exists {
				return p, fmt.Errorf("%w: attached host for %s", errExpectedInventoryPending, endpoint.Label)
			}
			if !isCompute(parent.Kind) {
				return p, fmt.Errorf("DPU %s requires an imported attached host", endpoint.Label)
			}
			mac, _ := interfaceIdentity(declared[endpoint.Label], "bmc")
			d = device{Label: endpoint.Label, Kind: endpoint.Type, ProductName: str(obj(declared[endpoint.Label]["dmi"])["product_name"]), Parent: parent.Label, Serial: equipmentSerial(declared[endpoint.Label]), MAC: mac}
			ok = true
		}
		if ok && ((isCompute(d.Kind) && isCompute(endpoint.Type)) || (strings.HasSuffix(d.Kind, "nvl-switch-tray") && strings.HasSuffix(endpoint.Type, "nvl-switch-tray")) || (strings.Contains(d.Kind, "power-shelf") && strings.Contains(endpoint.Type, "power-shelf"))) {
			d.Kind = endpoint.Type
		}
		if !ok {
			return p, fmt.Errorf("%w: %s", errExpectedInventoryPending, endpoint.Label)
		}
		if d.Kind != endpoint.Type || d.Serial == "" || d.Serial != equipmentSerial(declared[endpoint.Label]) {
			return p, fmt.Errorf("import matching expected inventory before enrollment: %s", endpoint.Label)
		}
		if len(endpoint.BMC.Ports) != 1 || endpoint.BMC.Ports[0].TargetPort < 1 {
			return p, fmt.Errorf("expected exactly one observed BMC listener for %s", d.Label)
		}
		d.Port = endpoint.BMC.Ports[0].TargetPort
		mac, ip := interfaceIdentity(declared[d.Label], "bmc")
		bmcIP, err := netip.ParseAddr(ip)
		if err != nil || !b.Contains(bmcIP) || !strings.EqualFold(mac, d.MAC) {
			return p, fmt.Errorf("BMC identity differs from prepared inventory: %s", d.Label)
		}
		d.IP = ip

		if strings.HasSuffix(d.Kind, "nvl-switch-tray") {
			d.NVOSMAC, d.NVOSIP = interfaceIdentity(declared[d.Label], "nvos")
			nvosIP, err := netip.ParseAddr(d.NVOSIP)
			parsedMAC, macErr := net.ParseMAC(d.NVOSMAC)
			if err != nil || !b.Contains(nvosIP) || nvosIP == bmcIP || macErr != nil || len(parsedMAC) != 6 || endpoint.NVOS == nil {
				return p, fmt.Errorf("switch requires a distinct prepared NVOS identity and observed listeners: %s", d.Label)
			}
			d.NVOSMAC = strings.ToLower(parsedMAC.String())
			expectedMACs := array(d.Current["nvosMacAddresses"])
			if interfaces, present := d.Current["nvosInterfaces"]; present {
				expectedMACs = nil
				for _, raw := range array(interfaces) {
					expectedMACs = append(expectedMACs, obj(raw)["macAddress"])
				}
			}
			if len(expectedMACs) != 1 || !strings.EqualFold(str(expectedMACs[0]), d.NVOSMAC) {
				return p, fmt.Errorf("expected NVOS identity differs from prepared switch: %s", d.Label)
			}
			ports := map[int]int{}
			for _, port := range endpoint.NVOS.Ports {
				public := port.Port
				switch strings.ToLower(port.Protocol) {
				case "nvue":
					public = 443
				case "ssh", "sftp", "ssh/sftp":
					public = 22
				case "nmx-c", "nmxc":
					public = 9370
				}
				if port.TargetPort < 1 || port.TargetPort > 65535 || ports[public] != 0 {
					return p, fmt.Errorf("invalid or duplicate observed NVOS listener")
				}
				ports[public] = port.TargetPort
			}
			d.NVUEPort, d.SSHPort, d.NMXCPort = ports[443], ports[22], ports[9370]
			if d.NVUEPort == 0 || d.SSHPort == 0 || d.NMXCPort == 0 {
				return p, fmt.Errorf("switch requires observed NVUE, SSH and NMX-C listeners")
			}
		}
		if isCompute(d.Kind) || d.Kind == "bluefield-dpu" {
			sourceMAC, sourceIP, err := sourceIdentity(declared[d.Label], declared)
			if err != nil {
				return p, err
			}
			ip = sourceIP
			h, _ := netip.ParsePrefix(sourcePrefix(d.Kind, len(array(declared[d.Label]["attachments"])) > 0, r.HostNetwork, r.AdminNetwork, r.DPUOSNetwork))
			hostIP, err := netip.ParseAddr(ip)
			if err != nil || !h.Contains(hostIP) {
				return p, fmt.Errorf("host address outside prepared prefix: %s", d.Label)
			}
			d.HostIP = ip
			d.HostMAC = sourceMAC
			hm, e := net.ParseMAC(d.HostMAC)
			if e != nil {
				return p, fmt.Errorf("invalid host MAC for %s", d.Label)
			}
			d.HostMAC = strings.ToLower(hm.String())
		}
		for _, v := range []string{d.MAC, d.Serial, d.HostMAC, d.NVOSMAC, d.IP, d.HostIP, d.NVOSIP} {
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
		NVOSMAC, NVOSIP                         string
		NVUEPort, SSHPort, NMXCPort             int
		Port                                    int
	}
	ids := []identity{}
	for _, d := range p.Devices {
		ids = append(ids, identity{Label: d.Label, Serial: d.Serial, MAC: d.MAC, IP: d.IP, HostMAC: d.HostMAC, HostIP: d.HostIP, Port: d.Port, NVOSMAC: d.NVOSMAC, NVOSIP: d.NVOSIP, NVUEPort: d.NVUEPort, SSHPort: d.SSHPort, NMXCPort: d.NMXCPort})
	}
	data, _ := json.Marshal(struct {
		Site, Dataset, Namespace, Name, RMSNamespace, RMSRelease string
		IDs                                                      []identity
	}{r.SiteID, s.DatasetSHA256, s.Namespace, s.Name, r.RMSNamespace, r.RMSRelease, ids})
	sum := sha256.Sum256(data)
	p.Fingerprint = hex.EncodeToString(sum[:])
	if r.GoScoutImage != "" {
		mode := sha256.Sum256([]byte(p.Fingerprint + "|go-host-scout-v1"))
		p.Fingerprint = hex.EncodeToString(mode[:])
	}
	return p, nil
}
