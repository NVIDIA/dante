// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/dataset"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestDatasetCredentialBatchesValidateEntireInput(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	credentials := make([]nico.BMCRootCredential, 130)
	for i := range credentials {
		credentials[i] = nico.BMCRootCredential{MACAddress: fmt.Sprintf("02:00:00:00:00:%02x", i), Username: "lab", Password: "test-only"}
	}
	c := NewClient("")
	certificate, err := c.CreateClientCertificate(nico.ClientCertificateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ReconcileStratumSIMDatasetCredentials(context.Background(), certificate, nico.ForgeAdminRequest{Credentials: credentials}); err != nil {
		t.Fatal(err)
	}
	if err := c.ReconcileStratumSIMDatasetCredentials(context.Background(), nil, nico.ForgeAdminRequest{Credentials: credentials}); err == nil {
		t.Fatal("accepted missing certificate")
	}
	credentials[129] = credentials[0]
	if err := c.ReconcileStratumSIMDatasetCredentials(context.Background(), &ClientCertificate{dryRun: true}, nico.ForgeAdminRequest{Credentials: credentials}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("did not reject duplicate across batch boundary: %v", err)
	}
}

func testDatasetEnrollmentRequest() StratumSIMDatasetEnrollmentRequest {
	r := StratumSIMDatasetEnrollmentRequest{SHA256: strings.Repeat("a", 64), Username: "lab", Password: "test-only", Model: &dataset.Model{Version: "dante-tray-host-v1"}}
	i := 0
	for _, role := range []struct {
		name, kind string
		count      int
	}{{"host", "compute-tray", 18}, {"switch", "nvl-switch-tray", 9}, {"power_shelf", "power-shelf-110kw", 4}} {
		for n := 0; n < role.count; n++ {
			i++
			r.Model.Devices = append(r.Model.Devices, dataset.Device{Label: fmt.Sprintf("device-%d", i), Type: "vera-rubin-" + role.kind, Role: role.name, Rack: "rack-a", BMCMAC: fmt.Sprintf("02:00:00:00:01:%02x", i), HostMAC: fmt.Sprintf("02:00:00:00:02:%02x", i), BMCAddress: fmt.Sprintf("198.19.0.%d", i), ExpectedSerial: fmt.Sprintf("SERIAL-%d", i)})
		}
	}
	return r
}

func TestDatasetShelfLinksUseActualBMCOwnershipNotSerialAsName(t *testing.T) {
	d := dataset.Device{Label: "shelf-a", Role: "power_shelf", Rack: "rack-a", BMCMAC: "02:00:00:00:00:01", BMCAddress: "198.19.0.1", ExpectedSerial: "STRATUMSIM-shelf-a"}
	shelf := map[string]any{"id": map[string]string{"id": "ps100-example"}, "rack_id": map[string]string{"id": datasetRackID(d.Rack)}, "bmc_info": map[string]string{"mac": d.BMCMAC, "ip": d.BMCAddress}, "metadata": map[string]any{"name": d.Label, "labels": []any{map[string]string{"key": "dante.source", "value": "stratumsim"}}}}
	raw, _ := json.Marshal([]any{shelf})
	links, err := datasetPowerShelfLinks(raw, map[string]dataset.Device{d.BMCMAC: d})
	if err != nil || links[d.BMCMAC] != "ps100-example" {
		t.Fatalf("actual shelf not linked: %v", err)
	}
	shelf["rack_id"] = map[string]string{"id": "foreign"}
	raw, _ = json.Marshal([]any{shelf})
	if _, err = datasetPowerShelfLinks(raw, map[string]dataset.Device{d.BMCMAC: d}); err == nil {
		t.Fatal("accepted foreign rack")
	}
}

func TestDatasetShelfLinksRespectBulkReadLimit(t *testing.T) {
	var ids []json.RawMessage
	devices := map[string]dataset.Device{}
	rows := map[string]any{}
	for i := 0; i < 328; i++ {
		id := fmt.Sprintf("shelf-%d", i)
		encoded, _ := json.Marshal(id)
		ids = append(ids, encoded)
		d := dataset.Device{Label: id, Role: "power_shelf", Rack: "rack-a", BMCMAC: fmt.Sprintf("02:00:00:00:%02x:%02x", i/256, i%256), BMCAddress: fmt.Sprintf("198.19.%d.%d", i/250, i%250+1)}
		devices[d.BMCMAC] = d
		rows[id] = map[string]any{"id": map[string]string{"id": id}, "rack_id": map[string]string{"id": datasetRackID(d.Rack)}, "bmc_info": map[string]string{"mac": d.BMCMAC, "ip": d.BMCAddress}, "metadata": map[string]any{"name": d.Label, "labels": []any{map[string]string{"key": "dante.source", "value": "stratumsim"}}}}
	}
	calls := 0
	links, err := datasetPowerShelfLinksBatched(ids, devices, func(batch []json.RawMessage) (json.RawMessage, error) {
		calls++
		if len(batch) > 64 {
			t.Fatalf("unbounded shelf lookup: %d", len(batch))
		}
		var response []any
		for _, raw := range batch {
			var id string
			if err := json.Unmarshal(raw, &id); err != nil {
				return nil, err
			}
			response = append(response, rows[id])
		}
		return json.Marshal(response)
	})
	if err != nil || len(links) != 328 || calls != 6 {
		t.Fatalf("incomplete batched shelf lookup: links=%d calls=%d error=%v", len(links), calls, err)
	}
}

func TestDatasetEnrollmentPlan(t *testing.T) {
	r := testDatasetEnrollmentRequest()
	profiles, records, err := datasetEnrollmentPlan(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || len(records) != 32 {
		t.Fatal("incomplete rack registration")
	}
	if records[0].Role != "rack" {
		t.Fatal("rack must be registered first")
	}
	for _, record := range records {
		raw, _ := json.Marshal(record.Values)
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		delete(got, "bmc_password")
		delete(got, "bmc_username")
		// Match actual Forge normalization, not only an echoed request.
		if mac, ok := got["bmc_mac_address"].(string); ok {
			got["bmc_mac_address"] = strings.ToUpper(mac)
		}
		labels := got["metadata"].(map[string]any)["labels"].([]any)
		labels[0], labels[1] = labels[1], labels[0]
		if nics, ok := got["host_nics"].([]any); ok {
			for _, item := range nics {
				nic := item.(map[string]any)
				delete(nic, "role")
				nic["mac_address"] = strings.ToUpper(nic["mac_address"].(string))
			}
		}
		found, err := matchDatasetRecord(record, []map[string]any{got})
		if err != nil || !found {
			t.Fatalf("retry rejected %s: %v", record.Label, err)
		}
		if record.Role != "rack" {
			got["bmc_mac_address"] = "02:ff:ff:ff:ff:ff"
			if _, err = matchDatasetRecord(record, []map[string]any{got}); err == nil {
				t.Fatal("accepted identity collision")
			}
		}
	}
	r.Model.Devices = r.Model.Devices[:30]
	if _, _, err = datasetEnrollmentPlan(r); err == nil {
		t.Fatal("accepted partial rack")
	}
}

func TestDatasetEnrollmentRejectsUnscopedInputs(t *testing.T) {
	for _, change := range []func(*StratumSIMDatasetEnrollmentRequest){
		func(r *StratumSIMDatasetEnrollmentRequest) { r.SHA256 = strings.Repeat("z", 64) },
		func(r *StratumSIMDatasetEnrollmentRequest) { r.Model.Devices[0].BMCAddress = "192.168.50.2" },
		func(r *StratumSIMDatasetEnrollmentRequest) { r.Model.Devices[0].HostMAC = r.Model.Devices[1].BMCMAC },
		func(r *StratumSIMDatasetEnrollmentRequest) { r.Model.Devices[0].Type = "dgx-h100" },
	} {
		r := testDatasetEnrollmentRequest()
		change(&r)
		if _, _, err := datasetEnrollmentPlan(r); err == nil {
			t.Fatal("accepted unscoped dataset registration")
		}
	}
}

func TestDatasetEnrollmentRejectsForeignAndDuplicateRecords(t *testing.T) {
	r := testDatasetEnrollmentRequest()
	_, records, _ := datasetEnrollmentPlan(r)
	want := records[1]
	raw, _ := json.Marshal(want.Values)
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	got["metadata"] = map[string]any{"name": want.Label}
	if _, err := matchDatasetRecord(want, []map[string]any{got}); err == nil {
		t.Fatal("adopted unowned record")
	}
	r.Model.Devices[1].BMCMAC = r.Model.Devices[0].BMCMAC
	if _, _, err := datasetEnrollmentPlan(r); err == nil {
		t.Fatal("accepted duplicate BMC")
	}
}
