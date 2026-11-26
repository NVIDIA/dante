// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
	"github.com/nvidia/dante/src/dante/pkg/log"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
)

//go:embed stratumsim_dataset_profiles.py
var stratumSIMDatasetProfiles string

type StratumSIMDatasetEnrollmentRequest struct {
	Model              *dataset.Model
	SHA256             string
	Username           string
	Password           string
	Router             string
	PerformanceProfile string
}

type datasetExpectedRecord struct {
	Role, Label, Method, Collection, IDField string
	Values                                   map[string]any
}

// ReconcileStratumSIMDatasetCredentials keeps large inventories within each
// Forge session's deadline. Credential writes are idempotent on retry.
func (c Client) ReconcileStratumSIMDatasetCredentials(ctx context.Context, certificate *ClientCertificate, req nico.ForgeAdminRequest) error {
	validated, err := nico.NormalizeForgeAdminRequest(req)
	if err != nil {
		return err
	}
	started := time.Now()
	log.Notice("Dataset BMC credential registration started", "credentials", len(validated.Credentials), "workers", datasetWorkers(ctx, 1, 64))
	if datasetWorkers(ctx, 1, 64) > 1 && c.datasetSession != nil {
		err := forEachStratumSIMDatasetItem(ctx, len(validated.Credentials), func(ctx context.Context, index int) error {
			batch := validated
			batch.Credentials = validated.Credentials[index : index+1]
			return c.ReconcileBMCRootCredentials(ctx, certificate, batch)
		})
		log.Notice("Dataset BMC credential registration finished", "elapsed_seconds", time.Since(started).Seconds(), "succeeded", err == nil)
		return err
	}
	for start := 0; start < len(validated.Credentials); start += 64 {
		batch := validated
		batch.Credentials = validated.Credentials[start:min(start+64, len(validated.Credentials))]
		if err := c.ReconcileBMCRootCredentials(ctx, certificate, batch); err != nil {
			return fmt.Errorf("dataset BMC credential batch starting at %d: %w", start, err)
		}
	}
	log.Notice("Dataset BMC credential registration finished", "elapsed_seconds", time.Since(started).Seconds(), "succeeded", true)
	return nil
}

func datasetRackID(label string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("dante-stratumsim-rack-v1:"+label)).String()
}

type StratumSIMDatasetDeviceLink = dataset.DeviceLink

func (c Client) GetStratumSIMDatasetDeviceLinks(ctx context.Context, certificate *ClientCertificate, model *dataset.Model) ([]StratumSIMDatasetDeviceLink, error) {
	if certificate == nil || model == nil {
		return nil, fmt.Errorf("dataset links require a certificate and identity model")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return nil, dante_exec.RecordActionEvent("nico read dataset managed-device links", nil)
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return nil, err
	}
	byMAC := map[string]dataset.Device{}
	for _, d := range model.Devices {
		byMAC[strings.ToLower(d.BMCMAC)] = d
	}
	result := []StratumSIMDatasetDeviceLink{}
	err = c.withForgeAdmin(ctx, certificate, target, func(ctx context.Context, conn grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		// Some NICo revisions join shelf serial to config.name in the linked
		// expected API. Keep the source label/name intact; reconcile against
		// the actual shelf's BMC, rack and owned metadata instead of renaming it.
		ids, e := invokeStratumSIMHostJSON(ctx, conn, service, "FindPowerShelfIds", map[string]any{})
		if e != nil {
			return e
		}
		var shelfIDs []json.RawMessage
		if len(ids["ids"]) > 0 {
			if e = json.Unmarshal(ids["ids"], &shelfIDs); e != nil {
				return e
			}
		}
		shelfLinks := map[string]string{}
		if len(shelfIDs) > 0 {
			shelfLinks, e = datasetPowerShelfLinksBatched(shelfIDs, byMAC, func(ids []json.RawMessage) (json.RawMessage, error) {
				shelves, err := invokeStratumSIMHostJSON(ctx, conn, service, "FindPowerShelvesByIds", map[string]any{"power_shelf_ids": ids})
				return shelves["power_shelves"], err
			})
			if e != nil {
				return e
			}
		}
		for _, kind := range []struct{ role, method, collection, expected, id, serial string }{
			{"host", "GetAllExpectedMachinesLinked", "expected_machines", "expected_machine_id", "machine_id", "chassis_serial_number"},
			{"switch", "GetAllExpectedSwitchesLinked", "expected_switches", "expected_switch_id", "switch_id", "switch_serial_number"},
			{"power_shelf", "GetAllExpectedPowerShelvesLinked", "expected_power_shelves", "expected_power_shelf_id", "power_shelf_id", "shelf_serial_number"}} {
			response, e := invokeStratumSIMHostJSON(ctx, conn, service, kind.method, map[string]any{})
			if e != nil {
				return e
			}
			var rows []map[string]any
			if len(response[kind.collection]) > 0 {
				if e = json.Unmarshal(response[kind.collection], &rows); e != nil {
					return e
				}
			}
			for _, row := range rows {
				mac, _ := row["bmc_mac_address"].(string)
				d, ok := byMAC[strings.ToLower(mac)]
				if !ok {
					continue
				}
				if d.Role != kind.role || row[kind.serial] != d.ExpectedSerial {
					return fmt.Errorf("dataset managed link identity mismatch for %s", d.Label)
				}
				expected, _ := row[kind.expected].(map[string]any)
				expectedID, _ := expected["value"].(string)
				if expectedID != uuid.NewSHA1(uuid.NameSpaceOID, []byte(model.Version+":expected:"+d.Label)).String() {
					return fmt.Errorf("dataset expected link ID mismatch for %s", d.Label)
				}
				id, _ := row[kind.id].(map[string]any)
				deviceID, _ := id["id"].(string)
				if kind.role == "power_shelf" {
					actual := shelfLinks[strings.ToLower(mac)]
					if deviceID != "" && deviceID != actual {
						return fmt.Errorf("dataset shelf link disagrees with actual BMC ownership for %s", d.Label)
					}
					deviceID = actual
				}
				result = append(result, StratumSIMDatasetDeviceLink{Label: d.Label, Role: d.Role, ExpectedID: expectedID, DeviceID: deviceID, Provisional: strings.HasPrefix(deviceID, "fm100p")})
			}
		}
		return nil
	})
	return result, err
}

func datasetPowerShelfLinksBatched(ids []json.RawMessage, devices map[string]dataset.Device, read func([]json.RawMessage) (json.RawMessage, error)) (map[string]string, error) {
	result := map[string]string{}
	// NICo defaults to at most 100 IDs per lookup. Keep the same conservative
	// 64-record bound used by the other dataset API operations.
	for start := 0; start < len(ids); start += 64 {
		raw, err := read(ids[start:min(start+64, len(ids))])
		if err != nil {
			return nil, err
		}
		links, err := datasetPowerShelfLinks(raw, devices)
		if err != nil {
			return nil, err
		}
		for mac, id := range links {
			if result[mac] != "" {
				return nil, fmt.Errorf("duplicate dataset shelf BMC across lookup batches")
			}
			result[mac] = id
		}
	}
	return result, nil
}

func datasetPowerShelfLinks(raw json.RawMessage, devices map[string]dataset.Device) (map[string]string, error) {
	var shelves []struct {
		ID struct {
			ID string `json:"id"`
		} `json:"id"`
		Rack struct {
			ID string `json:"id"`
		} `json:"rack_id"`
		Deleted any `json:"deleted"`
		BMC     struct {
			MAC string `json:"mac"`
			IP  string `json:"ip"`
		} `json:"bmc_info"`
		Metadata struct {
			Name   string                        `json:"name"`
			Labels []struct{ Key, Value string } `json:"labels"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(raw, &shelves); err != nil {
		return nil, err
	}
	result := map[string]string{}
	for _, shelf := range shelves {
		mac := strings.ToLower(shelf.BMC.MAC)
		d, exists := devices[mac]
		if !exists || d.Role != "power_shelf" {
			continue
		}
		owned := false
		for _, label := range shelf.Metadata.Labels {
			if label.Key == "dante.source" && label.Value == "stratumsim" {
				owned = true
			}
		}
		if !owned || shelf.Deleted != nil || shelf.ID.ID == "" || shelf.Metadata.Name != d.Label || shelf.BMC.IP != d.BMCAddress || shelf.Rack.ID != datasetRackID(d.Rack) || result[mac] != "" {
			return nil, fmt.Errorf("dataset shelf BMC/rack ownership mismatch for %s", d.Label)
		}
		result[mac] = shelf.ID.ID
	}
	return result, nil
}

func (c Client) ObserveStratumSIMDatasetEnrollment(ctx context.Context, certificate *ClientCertificate, model *dataset.Model, reExplore bool) ([]dataset.Endpoint, error) {
	if certificate == nil || model == nil {
		return nil, fmt.Errorf("dataset observation requires a certificate and model")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return nil, dante_exec.RecordActionEvent("nico observe dataset device enrollment", map[string]any{"reexplore": reExplore})
	}
	if len(model.Devices) > 64 {
		var endpoints []dataset.Endpoint
		for start := 0; start < len(model.Devices); start += 64 {
			batch := *model
			batch.Devices = model.Devices[start:min(start+64, len(model.Devices))]
			observed, err := c.ObserveStratumSIMDatasetEnrollment(ctx, certificate, &batch, reExplore)
			endpoints = append(endpoints, observed...)
			if err != nil {
				return endpoints, err
			}
		}
		return endpoints, nil
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return nil, err
	}
	addresses := []string{}
	for _, d := range model.Devices {
		addresses = append(addresses, d.BMCAddress)
	}
	var result []dataset.Endpoint
	err = c.withForgeAdmin(ctx, certificate, target, func(ctx context.Context, conn grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		if reExplore {
			if err := reExploreStratumSIMDatasetEndpoints(ctx, addresses, func(callCtx context.Context, method, address string) error {
				_, err := invokeStratumSIMHostJSON(callCtx, conn, service, method, map[string]any{"ip_address": address})
				return err
			}); err != nil {
				return err
			}
		}
		response, e := invokeStratumSIMHostJSON(ctx, conn, service, "FindExploredEndpointsByIds", map[string]any{"endpoint_ids": addresses})
		if e != nil {
			return e
		}
		if len(response["endpoints"]) > 0 {
			return json.Unmarshal(response["endpoints"], &result)
		}
		return nil
	})
	return result, err
}

func reExploreStratumSIMDatasetEndpoints(ctx context.Context, addresses []string, call func(context.Context, string, string) error) error {
	return forEachStratumSIMDatasetItem(ctx, len(addresses), func(ctx context.Context, index int) error {
		address := addresses[index]
		for _, method := range []string{"ClearSiteExplorationError", "ReExploreEndpoint"} {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := call(ctx, method, address); err != nil {
				// Expected records can be registered before Site Explorer creates
				// its first report. Re-exploration cannot accelerate that initial
				// discovery. Leave it to the normal, deadline-bounded link poll;
				// this is not evidence that the endpoint has been enrolled.
				if method == "ReExploreEndpoint" && status.Code(err) == codes.NotFound {
					log.Debug("Dataset endpoint awaiting initial discovery", "address", address)
					return nil
				}
				return fmt.Errorf("dataset endpoint %s %s: %w", address, method, err)
			}
		}
		return nil
	})
}

func datasetMetadata(label, sha string) map[string]any {
	return map[string]any{"name": label, "description": "StratumSIM dataset equipment; DANTE lab identity projection, not physical hardware",
		"labels": []any{map[string]any{"key": "dante.source", "value": "stratumsim"}, map[string]any{"key": "dante.dataset.sha256", "value": sha}}}
}

// Dataset profiles preserve the source vendor and counts. In particular,
// NVIDIA power shelves must not be mislabeled LiteOn to satisfy an RMS driver.
func datasetEnrollmentPlan(req StratumSIMDatasetEnrollmentRequest) (map[string]any, []datasetExpectedRecord, error) {
	if req.Model == nil || req.Model.Version != "dante-tray-host-v1" || len(req.Model.Devices) == 0 || len(req.SHA256) != 64 || req.Username == "" || req.Password == "" {
		return nil, nil, fmt.Errorf("dataset enrollment requires a modeled inventory, source fingerprint and BMC credentials")
	}
	if _, err := hex.DecodeString(req.SHA256); err != nil {
		return nil, nil, fmt.Errorf("invalid dataset source fingerprint")
	}
	counts := map[string]map[string]int{}
	seen := map[string]bool{}
	for _, d := range req.Model.Devices {
		if d.Rack == "" || !strings.HasPrefix(d.Type, "vera-rubin-") || (d.Role != "host" && d.Role != "switch" && d.Role != "power_shelf") {
			return nil, nil, fmt.Errorf("dataset enrollment profile is not implemented for %s (%s)", d.Label, d.Type)
		}
		keys := []string{"label:" + d.Label, "mac:" + strings.ToLower(d.BMCMAC), "ip:" + d.BMCAddress, "serial:" + d.ExpectedSerial}
		if d.Role == "host" {
			keys = append(keys, "mac:"+strings.ToLower(d.HostMAC))
		}
		for _, key := range keys {
			if seen[key] {
				return nil, nil, fmt.Errorf("duplicate dataset enrollment identity for %s", d.Label)
			}
			seen[key] = true
		}
		if !nico.ValidMACAddress(d.BMCMAC) || (d.Role == "host" && !nico.ValidMACAddress(d.HostMAC)) || d.ExpectedSerial == "" {
			return nil, nil, fmt.Errorf("invalid dataset enrollment identity for %s", d.Label)
		}
		address, err := netip.ParseAddr(d.BMCAddress)
		if err != nil || !netip.MustParsePrefix("198.19.0.0/16").Contains(address) {
			return nil, nil, fmt.Errorf("dataset BMC %s is outside the simulator range", d.Label)
		}
		if counts[d.Rack] == nil {
			counts[d.Rack] = map[string]int{}
		}
		counts[d.Rack][d.Role]++
	}
	profiles := map[string]any{}
	records := []datasetExpectedRecord{}
	racks := []string{}
	for rack := range counts {
		racks = append(racks, rack)
	}
	sort.Strings(racks)
	for _, rack := range racks {
		count := counts[rack]
		// A partial rack must not silently redefine NICo's readiness contract.
		if count["host"] != 18 || count["switch"] != 9 || count["power_shelf"] != 4 {
			return nil, nil, fmt.Errorf("registration of Vera Rubin rack %s requires its complete 18/9/4 inventory before registration", rack)
		}
		name := "DANTE_STRATUMSIM_VRNVL72_18_9_4"
		profiles[name] = map[string]any{"product_family": "vrnvl72", "rack_hardware_topology": "vr_nvl72r1_c2g4_topology",
			"rack_capabilities": map[string]any{"compute": map[string]any{"count": 18, "vendor": "NVIDIA"}, "switch": map[string]any{"count": 9, "vendor": "NVIDIA"}, "power_shelf": map[string]any{"count": 4, "vendor": "NVIDIA"}}}
		records = append(records, datasetExpectedRecord{Role: "rack", Label: rack, Method: "ExpectedRack", Collection: "expected_racks", IDField: "rack_id",
			Values: map[string]any{"rack_id": map[string]any{"id": datasetRackID(rack)}, "rack_profile_id": map[string]any{"id": name}, "metadata": datasetMetadata(rack, req.SHA256)}})
	}
	for _, d := range req.Model.Devices {
		id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(req.Model.Version+":expected:"+d.Label)).String()
		v := map[string]any{"bmc_mac_address": d.BMCMAC, "bmc_ip_address": d.BMCAddress, "bmc_username": req.Username, "bmc_password": req.Password,
			"bmc_retain_credentials": true, "rack_id": map[string]any{"id": datasetRackID(d.Rack)}, "metadata": datasetMetadata(d.Label, req.SHA256)}
		record := datasetExpectedRecord{Role: d.Role, Label: d.Label, Values: v}
		switch d.Role {
		case "host":
			record.Method, record.Collection, record.IDField = "ExpectedMachine", "expected_machines", "id"
			v["chassis_serial_number"] = d.ExpectedSerial
			v["dpu_mode"] = "NO_DPU"
			v["bmc_ip_allocation"] = "BMC_IP_ALLOCATION_TYPE_FIXED"
			v["host_nics"] = []any{map[string]any{"mac_address": d.HostMAC, "primary": true, "role": "EXPECTED_INTERFACE_ROLE_HOST", "ip_allocation": "EXPECTED_INTERFACE_IP_ALLOCATION_DYNAMIC"}}
			v["replace_host_nics"] = true
		case "switch":
			record.Method, record.Collection, record.IDField = "ExpectedSwitch", "expected_switches", "expected_switch_id"
			v["switch_serial_number"] = d.ExpectedSerial
		case "power_shelf":
			record.Method, record.Collection, record.IDField = "ExpectedPowerShelf", "expected_power_shelves", "expected_power_shelf_id"
			v["shelf_serial_number"] = d.ExpectedSerial
		}
		v[record.IDField] = map[string]any{"value": id}
		records = append(records, record)
	}
	return profiles, records, nil
}

// WaitForStratumSIMDatasetAPI waits for Forge listener readiness, which can lag
// Kubernetes readiness during a restart.
// Retry reads, not the profile mutation or registration batch.
func (c Client) WaitForStratumSIMDatasetAPI(ctx context.Context, certificate *ClientCertificate) error {
	if certificate == nil {
		return fmt.Errorf("dataset API readiness requires a certificate")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico wait for dataset API readiness", nil)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		_, err := c.GetStratumSIMRackProfiles(ctx, certificate)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("NICo API did not become ready after dataset profile update: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

// EnsureStratumSIMDatasetRackProfiles is an additive lab configuration overlay.
// It leaves existing profiles unchanged and is reapplied after a Helm redeploy.
func (c Client) EnsureStratumSIMDatasetRackProfiles(req StratumSIMDatasetEnrollmentRequest) error {
	if _, err := WithDatasetPerformance(context.Background(), req.PerformanceProfile); err != nil {
		return err
	}
	profiles, _, err := datasetEnrollmentPlan(req)
	if err != nil {
		return err
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("nico ensure simulator rack profiles", nil)
	}
	if !c.remote {
		return fmt.Errorf("dataset rack configuration requires the remote Kubernetes client")
	}
	payload, err := json.Marshal(map[string]any{"profiles": profiles, "proxy": req.Router, "sha256": req.SHA256, "performance_profile": req.PerformanceProfile})
	if err != nil {
		return err
	}
	output, err := c.RemoteScriptCapture(c.WithRemoteKubeconfig("python3 -c "+nico.ShellQuote(stratumSIMDatasetProfiles)+" "+nico.ShellQuote(string(payload))), nil)
	if err != nil {
		return fmt.Errorf("configure simulator rack profile: %w", err)
	}
	if !strings.Contains(output, "DANTE_DATASET_PROFILES_READY") {
		return fmt.Errorf("simulator rack profile rollout not confirmed")
	}
	return nil
}

func datasetRecordID(record datasetExpectedRecord) string {
	v, _ := record.Values[record.IDField].(map[string]any)
	key := "value"
	if record.Role == "rack" {
		key = "id"
	}
	id, _ := v[key].(string)
	return id
}

// matchDatasetRecord treats registration as create-or-confirm, never an
// overwrite. A collision with any existing record aborts before creating any
// member of the batch. Credentials are deliberately absent from errors.
func matchDatasetRecord(want datasetExpectedRecord, existing []map[string]any) (bool, error) {
	matched := false
	for _, got := range existing {
		idJSON, _ := json.Marshal(got[want.IDField])
		wantID, _ := json.Marshal(want.Values[want.IDField])
		collision := string(idJSON) == string(wantID)
		for _, key := range []string{"bmc_mac_address", "bmc_ip_address", "chassis_serial_number", "switch_serial_number", "shelf_serial_number"} {
			if v, ok := want.Values[key]; ok && v != "" && datasetContainsValue(got[key], v) {
				collision = true
			}
		}
		if !collision {
			continue
		}
		if matched {
			return false, fmt.Errorf("ambiguous existing NICo identity for %s", want.Label)
		}
		matched = true
		for _, key := range []string{want.IDField, "rack_id", "rack_profile_id", "bmc_mac_address", "bmc_ip_address", "chassis_serial_number", "switch_serial_number", "shelf_serial_number", "metadata", "host_nics", "dpu_mode", "bmc_retain_credentials", "bmc_ip_allocation"} {
			if value, ok := want.Values[key]; ok {
				if !datasetContainsValue(got[key], value) {
					if key == "host_nics" {
						safe := []map[string]any{}
						items, _ := got[key].([]any)
						for _, item := range items {
							nic, _ := item.(map[string]any)
							safe = append(safe, map[string]any{"mac_address": nic["mac_address"], "primary": nic["primary"], "role": nic["role"], "ip_allocation": nic["ip_allocation"]})
						}
						return false, fmt.Errorf("existing NICo host NICs differ for %s: observed %v", want.Label, safe)
					}
					if key == "bmc_mac_address" {
						return false, fmt.Errorf("existing NICo BMC MAC differs for %s: observed %v, expected %v; refusing replacement", want.Label, got[key], value)
					}
					return false, fmt.Errorf("existing NICo %s differs for %s (%s); refusing replacement", want.Role, want.Label, key)
				}
			}
		}
	}
	return matched, nil
}

func datasetContainsValue(got, want any) bool {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return false
		}
		for k, v := range w {
			// NICo's legacy Host role may be omitted on readback; the RPC
			// contract defines omission as Host, never DPU or Host BMC.
			if k == "role" && g[k] == nil && v == "EXPECTED_INTERFACE_ROLE_HOST" {
				continue
			}
			if !datasetContainsValue(g[k], v) {
				return false
			}
		}
		return true
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return false
		}
		// NICo stores metadata labels as a map and may reorder them.
		used := make([]bool, len(g))
		for _, v := range w {
			found := false
			for i, candidate := range g {
				if !used[i] && datasetContainsValue(candidate, v) {
					used[i] = true
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	default:
		if w, ok := want.(string); ok && nico.ValidMACAddress(w) {
			g, ok := got.(string)
			return ok && strings.EqualFold(g, w)
		}
		a, _ := json.Marshal(got)
		b, _ := json.Marshal(want)
		return string(a) == string(b)
	}
}

// RegisterStratumSIMDataset creates real NICo expected records through Forge
// APIs and confirms every identity by readback. Expected registration is NOT
// managed-device enrollment: that separate distinction is kept in the report.
func (c Client) RegisterStratumSIMDataset(ctx context.Context, certificate *ClientCertificate, req StratumSIMDatasetEnrollmentRequest) (*dataset.Enrollment, error) {
	profiles, records, err := datasetEnrollmentPlan(req)
	if err != nil {
		return nil, err
	}
	report := &dataset.Enrollment{}
	if certificate == nil {
		return report, fmt.Errorf("dataset enrollment requires a NICo certificate")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return report, dante_exec.RecordActionEvent("nico register selected dataset racks and devices", map[string]any{"records": len(records)})
	}
	live, err := c.GetStratumSIMRackProfiles(ctx, certificate)
	if err != nil {
		return report, err
	}
	for name := range profiles {
		found := false
		for _, p := range live {
			if p.ID.ID == name && p.Profile.Capabilities.Compute.Count == 18 && p.Profile.Capabilities.Switch.Count == 9 && p.Profile.Capabilities.PowerShelf.Count == 4 && p.Profile.Topology == "RACK_HARDWARE_TOPOLOGY_VR_NVL72R1_C2G4" {
				found = true
			}
		}
		if !found {
			return report, fmt.Errorf("NICo has not loaded compatible dataset rack profile %s", name)
		}
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return report, err
	}
	started := time.Now()
	log.Notice("Dataset expected registration started", "selected_records", len(records), "workers", datasetWorkers(ctx, 1, 32))
	existing, err := c.readStratumSIMDatasetExpectedInventory(ctx, certificate, target)
	if err != nil {
		return report, err
	}
	// Validate the entire selected scope before any registration writes. The
	// snapshot is run-local, never restored from an earlier task report.
	for _, record := range records {
		if _, err := matchDatasetRecord(record, existing[record.Collection]); err != nil {
			return report, err
		}
	}
	for start := 0; start < len(records); start += 64 {
		batch, err := c.registerStratumSIMDatasetRecords(ctx, certificate, target, records[start:min(start+64, len(records))], existing)
		report.Records = append(report.Records, batch.Records...)
		if err != nil {
			return report, err
		}
		log.Notice("Dataset expected registration progress", "verified_records", len(report.Records), "selected_records", len(records), "elapsed_seconds", time.Since(started).Seconds())
	}
	// Exact readbacks prove each write; the final full snapshot additionally
	// catches colliding records introduced concurrently under a different ID.
	final, err := c.readStratumSIMDatasetExpectedInventory(ctx, certificate, target)
	if err != nil {
		return report, err
	}
	for _, record := range records {
		found, err := matchDatasetRecord(record, final[record.Collection])
		if err != nil {
			return report, err
		}
		if !found {
			return report, fmt.Errorf("dataset final NICo readback missing %s", record.Label)
		}
	}
	report.ExpectedVerified = true
	log.Notice("Dataset expected registration finished", "verified_records", len(records), "elapsed_seconds", time.Since(started).Seconds())
	return report, nil
}

func (c Client) readStratumSIMDatasetExpectedInventory(ctx context.Context, certificate *ClientCertificate, target forgeAdminTarget) (map[string][]map[string]any, error) {
	existing := map[string][]map[string]any{}
	err := c.withForgeAdmin(ctx, certificate, target, func(ctx context.Context, conn grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		for collection, method := range map[string]string{"expected_racks": "GetAllExpectedRacks", "expected_machines": "GetAllExpectedMachines", "expected_switches": "GetAllExpectedSwitches", "expected_power_shelves": "GetAllExpectedPowerShelves"} {
			response, err := invokeStratumSIMHostJSON(ctx, conn, service, method, map[string]any{})
			if err != nil {
				return err
			}
			var rows []map[string]any
			if len(response[collection]) > 0 {
				if err := json.Unmarshal(response[collection], &rows); err != nil {
					return err
				}
			}
			existing[collection] = rows
		}
		return nil
	})
	return existing, err
}

// Each bounded batch gets its own Forge call deadline and exact readback.
// Retrying the task confirms earlier batches instead of recreating them.
func (c Client) registerStratumSIMDatasetRecords(ctx context.Context, certificate *ClientCertificate, target forgeAdminTarget, records []datasetExpectedRecord, existing map[string][]map[string]any) (*dataset.Enrollment, error) {
	report := &dataset.Enrollment{}
	err := c.withForgeAdmin(ctx, certificate, target, func(ctx context.Context, conn grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		found := map[string]bool{}
		for _, record := range records {
			yes, e := matchDatasetRecord(record, existing[record.Collection])
			if e != nil {
				return e
			}
			found[record.Label] = yes
		}
		completed := make([]bool, len(records))
		writeErr := registerStratumSIMDatasetRecordWrites(ctx, records, func(ctx context.Context, index int) error {
			record := records[index]
			if !found[record.Label] {
				if _, e := invokeStratumSIMHostJSON(ctx, conn, service, "Add"+record.Method, record.Values); e != nil {
					return fmt.Errorf("register dataset %s %s: %w", record.Role, record.Label, e)
				}
			}
			completed[index] = true
			return nil
		})
		for index, record := range records {
			if completed[index] {
				report.Records = append(report.Records, dataset.Registration{Label: record.Label, Role: record.Role, ExpectedID: datasetRecordID(record), Reused: found[record.Label]})
			}
		}
		if writeErr != nil {
			return writeErr
		}
		if err := verifyStratumSIMDatasetExpectedRecords(ctx, records, func(ctx context.Context, method string, query map[string]any) (map[string]any, error) {
			response, err := invokeStratumSIMHostJSON(ctx, conn, service, method, query)
			if err != nil {
				return nil, err
			}
			row := map[string]any{}
			for key, raw := range response {
				var value any
				if err := json.Unmarshal(raw, &value); err != nil {
					return nil, err
				}
				row[key] = value
			}
			return row, nil
		}); err != nil {
			return err
		}
		for i := range records {
			report.Records[i].Verified = true
		}
		report.ExpectedVerified = true
		return nil
	})
	return report, err
}

func verifyStratumSIMDatasetExpectedRecords(ctx context.Context, records []datasetExpectedRecord, read func(context.Context, string, map[string]any) (map[string]any, error)) error {
	return forEachStratumSIMDatasetItem(ctx, len(records), func(ctx context.Context, index int) error {
		record := records[index]
		query := map[string]any{record.IDField: record.Values[record.IDField]}
		if record.Role == "rack" {
			query["rack_id"] = datasetRecordID(record)
		}
		row, err := read(ctx, "Get"+record.Method, query)
		if err != nil {
			return fmt.Errorf("read back dataset %s: %w", record.Label, err)
		}
		found, err := matchDatasetRecord(record, []map[string]any{row})
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("dataset NICo readback missing %s", record.Label)
		}
		return nil
	})
}

// Expected devices reference racks. Finish all rack writes before scheduling
// devices, including batches that straddle the rack/device boundary. Join every
// write before readback or return; uncertain mutations are never replayed here.
func registerStratumSIMDatasetRecordWrites(ctx context.Context, records []datasetExpectedRecord, write func(context.Context, int) error) error {
	for _, racks := range []bool{true, false} {
		indices := []int{}
		for index, record := range records {
			if (record.Role == "rack") == racks {
				indices = append(indices, index)
			}
		}
		if err := forEachStratumSIMDatasetWorker(ctx, len(indices), datasetWorkers(ctx, 1, 32), func(ctx context.Context, index int) error {
			return write(ctx, indices[index])
		}); err != nil {
			return err
		}
	}
	return nil
}

// StratumSIMRackProfile is the credential-free capability contract returned by
// NICo, not a profile inferred from simulator equipment counts.
type StratumSIMRackProfile struct {
	ID struct {
		ID string `json:"id"`
	} `json:"rack_profile_id"`
	Profile struct {
		ProductFamily string `json:"product_family"`
		Topology      string `json:"rack_hardware_topology"`
		Capabilities  struct {
			Compute struct {
				Count int `json:"count"`
			} `json:"compute"`
			Switch struct {
				Count int `json:"count"`
			} `json:"switch"`
			PowerShelf struct {
				Count int `json:"count"`
			} `json:"power_shelf"`
		} `json:"capabilities"`
	} `json:"profile"`
}

func (c Client) GetStratumSIMRackProfiles(ctx context.Context, certificate *ClientCertificate) ([]StratumSIMRackProfile, error) {
	if certificate == nil {
		return nil, fmt.Errorf("dataset enrollment requires a NICo certificate")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return nil, dante_exec.RecordActionEvent("nico inspect dataset rack profiles", nil)
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return nil, err
	}
	var profiles []StratumSIMRackProfile
	err = c.withForgeAdmin(ctx, certificate, target, func(ctx context.Context, conn grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		response, err := invokeStratumSIMHostJSON(ctx, conn, service, "ListRackProfiles", map[string]any{})
		if err != nil {
			return err
		}
		if len(response["rack_profiles"]) == 0 {
			return nil
		}
		return json.Unmarshal(response["rack_profiles"], &profiles)
	})
	return profiles, err
}

// StratumSIMDatasetPreservedBMCs checks the entire expected inventory before a
// site-wide proxy change. Unknown/physical device classes fail closed; existing
// single-host simulators must subsequently be matched to owned live Services.
func (c Client) StratumSIMDatasetPreservedBMCs(ctx context.Context, certificate *ClientCertificate, model *dataset.Model) ([]StratumSIMPreservedBMC, error) {
	if certificate == nil || model == nil {
		return nil, fmt.Errorf("dataset routing requires a certificate and identity model")
	}
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		return nil, dante_exec.RecordActionEvent("nico verify preserved simulator BMC routes", nil)
	}
	target, err := normalizeForgeAdminTarget("", "", 0, "")
	if err != nil {
		return nil, err
	}
	known := map[string]dataset.Device{}
	for _, d := range model.Devices {
		known[strings.ToLower(d.BMCMAC)] = d
	}
	result := []StratumSIMPreservedBMC{}
	err = c.withForgeAdmin(ctx, certificate, target, func(ctx context.Context, conn grpc.ClientConnInterface, service protoreflect.ServiceDescriptor) error {
		for _, kind := range []struct{ method, collection, serial string }{{"GetAllExpectedMachines", "expected_machines", "chassis_serial_number"}, {"GetAllExpectedSwitches", "expected_switches", "switch_serial_number"}, {"GetAllExpectedPowerShelves", "expected_power_shelves", "shelf_serial_number"}} {
			response, e := invokeStratumSIMHostJSON(ctx, conn, service, kind.method, map[string]any{})
			if e != nil {
				return e
			}
			var rows []map[string]any
			if len(response[kind.collection]) > 0 {
				if e = json.Unmarshal(response[kind.collection], &rows); e != nil {
					return e
				}
			}
			for _, row := range rows {
				mac, _ := row["bmc_mac_address"].(string)
				ip, _ := row["bmc_ip_address"].(string)
				serial, _ := row[kind.serial].(string)
				if d, ok := known[strings.ToLower(mac)]; ok {
					if ip != d.BMCAddress || serial != d.ExpectedSerial {
						return fmt.Errorf("existing dataset BMC identity differs for %s", d.Label)
					}
					continue
				}
				// Existing single-host registration uses nicoExpectedMachineSerial:
				// long native serials become DANTE-STRATUM-<hash>. Both supported
				// prefixes still require an exact live owned-Service identity match.
				ownedSerial := strings.HasPrefix(serial, "STRATUMSIM-") || strings.HasPrefix(serial, "DANTE-STRATUM-")
				if kind.collection != "expected_machines" || !ownedSerial || !nico.ValidMACAddress(mac) || ip == "" {
					return fmt.Errorf("site contains an unmodeled BMC (%s, MAC %s, IP %s); refusing dataset site-wide proxy change", kind.collection, mac, ip)
				}
				result = append(result, StratumSIMPreservedBMC{Address: ip, MAC: mac, Serial: serial})
			}
		}
		return nil
	})
	return result, err
}
