// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixture = `{"name":"Another operator's rack","equipment":[{"label":"rack-z","type":"vera-rubin-nvl72-rack","children":["host-z"]},{"label":"host-z","type":"vera-rubin-compute-tray","container":"rack-z","parent":"rack-z","protocols":[{"type":"Redfish","address":"0.0.0.0","port":16000}]}]}`

func inventoryRequest(t *testing.T) factorytypes.InventoryRequest {
	t.Helper()
	dir := t.TempDir()
	if e := os.WriteFile(filepath.Join(dir, "source.yaml"), []byte(fixture), 0600); e != nil {
		t.Fatal(e)
	}
	return factorytypes.InventoryRequest{Workspace: dir, DatasetFile: "source.yaml", OutputDataset: "prepared.yaml", OutputInventory: "expected.json", BMCNetwork: "198.18.32.0/24", HostNetwork: "198.19.64.0/24", BMCUsername: "sim-user", BMCPassword: "test-only"}
}
func request() Request {
	return Request{RMSNamespace: "other-rms", RMSRelease: "other-rms", Name: "other-fleet", Namespace: "other-core", CoreDeployment: "other-api", CoreService: "other-api", CoreCASecret: "other-cert", CoreConfigMap: "other-config", SiteAgentConfigMap: "other-agent", SiteID: "a624a16d-2b90-46d3-bb5a-87ec4cda915c", BMCNetwork: "198.18.32.0/24", HostNetwork: "198.19.64.0/24", NetworkImage: "example.invalid/network:pinned", ScoutImage: "example.invalid/scout:pinned", TimeoutSeconds: 300}
}
func prepared(t *testing.T) (Request, stratumsim.Result, []nico.ExpectedResourceSpec) {
	t.Helper()
	ir := inventoryRequest(t)
	if _, e := PrepareInventory(ir, false); e != nil {
		t.Fatal(e)
	}
	d, e := api.ReadDataset(ir.Workspace, ir.OutputDataset)
	if e != nil {
		t.Fatal(e)
	}
	rs, e := nico.ReadExpectedInventory(filepath.Join(ir.Workspace, ir.OutputInventory))
	if e != nil {
		t.Fatal(e)
	}
	r := request()
	r.Workspace = ir.Workspace
	r.DatasetFile = ir.OutputDataset
	return r, stratumsim.Result{Namespace: "other-sim", Name: "stratum", EndpointMode: "pod-ports", DatasetSHA256: d.SHA256, Devices: []stratumsim.Device{{Label: "host-z", Type: "vera-rubin-compute-tray", BMC: &stratumsim.Endpoint{Address: "192.0.2.7", Ports: []stratumsim.Port{{TargetPort: 16000}}}}}}, rs
}
func fakeRPC(records []nico.ExpectedResourceSpec) nico.SimulatorRPC {
	return func(ctx context.Context, method string, in map[string]any) (map[string]any, error) {
		out := map[string]any{}
		switch method {
		case "GetAllExpectedMachines":
			for _, r := range records {
				if r.Kind == nico.ExpectedMachineResource {
					out["expectedMachines"] = []any{map[string]any{"bmcMacAddress": r.ManagementMAC, "chassisSerialNumber": r.Desired["chassisSerialNumber"], "metadata": map[string]any{"name": r.Desired["name"]}, "bmcUsername": "sim-user", "bmcPassword": "test-only"}}
				}
			}
		}
		return out, nil
	}
}
func TestPrepareInventoryReproducibleAndPrivate(t *testing.T) {
	r := inventoryRequest(t)
	got, e := PrepareInventory(r, false)
	if e != nil {
		t.Fatal(e)
	}
	if got.Records != 2 {
		t.Fatalf("%+v", got)
	}
	for _, name := range []string{r.OutputDataset, r.OutputInventory} {
		info, e := os.Stat(filepath.Join(r.Workspace, name))
		if e != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("private output %s: %v", name, e)
		}
	}
	if _, e = PrepareInventory(r, false); e != nil {
		t.Fatal(e)
	}
	r.HostNetwork = "198.19.65.0/24"
	if _, e = PrepareInventory(r, false); e == nil {
		t.Fatal("changed identities overwrote prepared data")
	}
}
func TestPrepareInventoryDryRunNoFiles(t *testing.T) {
	r := inventoryRequest(t)
	got, e := PrepareInventory(r, true)
	if e != nil || !got.Planned {
		t.Fatal(got, e)
	}
	if _, e = os.Stat(filepath.Join(r.Workspace, r.OutputInventory)); !os.IsNotExist(e) {
		t.Fatal("dry run wrote credentials")
	}
}
func TestPrepareRefusesOutputEscape(t *testing.T) {
	r := inventoryRequest(t)
	r.OutputDataset = "../escape.json"
	if _, e := PrepareInventory(r, false); e == nil {
		t.Fatal("escaped workspace")
	}
}
func TestPlanUsesOtherOperatorInputsAndRejectsMismatch(t *testing.T) {
	r, s, records := prepared(t)
	c := Client{RPC: fakeRPC(records)}
	p, e := c.makePlan(context.Background(), r, s)
	if e != nil {
		t.Fatal(e)
	}
	d := p.Devices[0]
	if d.IP != "198.18.32.1" || d.HostIP != "198.19.64.1" || d.Port != 16000 || d.HostMAC == "" {
		t.Fatalf("%+v", d)
	}
	if strings.Contains(p.Fingerprint, "test-only") {
		t.Fatal("secret in identity")
	}
	s.DatasetSHA256 = "wrong"
	if _, e = c.makePlan(context.Background(), r, s); e == nil {
		t.Fatal("accepted different model")
	}
}
func TestProtectedScopeAndOverlappingPrefixes(t *testing.T) {
	r, s, _ := prepared(t)
	for _, ns := range []string{"nico-system", "nico-rest", "default", "kube-system"} {
		bad := r
		bad.Namespace = ns
		if validate(bad, s) == nil {
			t.Fatal("accepted", ns)
		}
	}
	r.HostNetwork = r.BMCNetwork
	if validate(r, s) == nil {
		t.Fatal("accepted overlapping address spaces")
	}
}
func TestEnrollmentPreflightProtectsExistingBinding(t *testing.T) {
	r, s, rs := prepared(t)
	c := Client{RPC: fakeRPC(rs)}
	p, e := c.makePlan(context.Background(), r, s)
	if e != nil {
		t.Fatal(e)
	}
	p.Devices[0].Current["bmcIpAddress"] = "192.0.2.200"
	if _, _, e = c.enrollmentPlan(context.Background(), r, p); e == nil {
		t.Fatal("overwrote existing binding")
	}
}
func TestEnrollmentPreservesCredentialsAndSemanticMAC(t *testing.T) {
	r, s, rs := prepared(t)
	c := Client{RPC: fakeRPC(rs)}
	p, e := c.makePlan(context.Background(), r, s)
	if e != nil {
		t.Fatal(e)
	}
	segments, updates, e := c.enrollmentPlan(context.Background(), r, p)
	if e != nil {
		t.Fatal(e)
	}
	if len(segments) != 4 || len(updates) != 1 || updates[0].Current["bmcPassword"] != "test-only" {
		t.Fatal("credentials not preserved")
	}
	p.Devices[0].Current = updates[0].Current
	nic := obj(array(p.Devices[0].Current["hostNics"])[0])
	nic["macAddress"] = strings.ToUpper(str(nic["macAddress"]))
	delete(nic, "role")
	_, updates, e = c.enrollmentPlan(context.Background(), r, p)
	if e != nil || len(updates) != 0 {
		t.Fatal("proto default/canonical MAC treated as identity change", e)
	}
}
func TestExplorerEditsOnlyTargetSection(t *testing.T) {
	o := map[string]any{"data": map[string]any{"site.toml": "[rms]\napi_url = \"http://test\"\n[site_explorer]\ncreate_machines = false\n[other]\nvalue = 3\n"}}
	if e := configureFleetExplorer(o, Request{ExploreMode: "nv-redfish"}); e != nil {
		t.Fatal(e)
	}
	s := str(obj(o["data"])["site.toml"])
	if !strings.Contains(s, "create_switches = true") || !strings.Contains(s, "[other]\nvalue = 3") || !strings.Contains(s, "api_url = \"http://test\"") {
		t.Fatal(s)
	}
}
func TestExplorerCoreAliases(t *testing.T) {
	const original = "[site_explorer]\ncreate_machines = false\n[rms]\napi_url = \"http://test\"\n"
	for _, tt := range []struct {
		name, secondKey, secondText string
		wantError                   bool
	}{
		{"identical aliases", "nico-api-site-config.toml", original, false},
		{"conflicting aliases", "nico-api-site-config.toml", original + "other = true\n", true},
		{"unrelated duplicate", "other.toml", original, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := map[string]any{"carbide-api-site-config.toml": original, tt.secondKey: tt.secondText}
			err := configureFleetExplorer(map[string]any{"data": data}, Request{ExploreMode: "nv-redfish"})
			if (err != nil) != tt.wantError {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantError {
				if data["carbide-api-site-config.toml"] != original || data[tt.secondKey] != tt.secondText {
					t.Fatal("rejected configuration was partially changed")
				}
			} else if data["carbide-api-site-config.toml"] != data[tt.secondKey] || !strings.Contains(str(data[tt.secondKey]), "create_machines = true") {
				t.Fatal("Core aliases were not updated together")
			}
		})
	}
}
func TestDryRunDoesNotRequireLiveClients(t *testing.T) {
	r, s, _ := prepared(t)
	got, e := (Client{DryRun: true}).Connect(context.Background(), r, s)
	if e != nil || !got.Planned || got.ReadyVerified {
		t.Fatal(got, e)
	}
}
func TestGeneratedModelHasMatchingBootMAC(t *testing.T) {
	r, s, rs := prepared(t)
	p, e := (Client{RPC: fakeRPC(rs)}).makePlan(context.Background(), r, s)
	if e != nil {
		t.Fatal(e)
	}
	d, e := api.ReadDataset(r.Workspace, r.DatasetFile)
	if e != nil {
		t.Fatal(e)
	}
	var doc map[string]any
	_ = json.Unmarshal(d.Payload(), &doc)
	found := false
	for _, v := range array(doc["equipment"]) {
		for _, n := range array(obj(v)["management_interfaces"]) {
			nic := obj(n)
			if nic["kind"] == "boot" {
				found = nic["mac"] == p.Devices[0].HostMAC
			}
		}
	}
	if !found {
		t.Fatal("boot NIC and Scout identity differ")
	}
}
