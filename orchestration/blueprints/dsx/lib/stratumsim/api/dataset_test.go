// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixture = `name: test rack
equipment:
  - {label: rack-a, type: rack}
  - label: switch-a
    type: vera-rubin-nvlink-switch
    container: rack-a
    protocols:
      - {type: Redfish, address: 0.0.0.0, port: 19001, username: operator, password: keep-private}
      - {type: NVOS, address: 0.0.0.0, nvue_port: 19101, ssh_port: 19201, nmxc_port: 19301}
  - {label: rack-b, type: rack}
  - label: compute-b
    type: vera-rubin-compute-tray
    container: rack-b
    parent: rack-a
    protocols: [{type: Redfish, address: 0.0.0.0, port: 19002}]
`

func parsedFixture(t *testing.T) *Dataset {
	t.Helper()
	d, err := ParseDataset([]byte(fixture))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDatasetPortMapPreservesManagementIdentity(t *testing.T) {
	d, err := ParseDataset([]byte(strings.Replace(fixture, "port: 19001", "port: 19001, endpoint_mode: port_map, management_interface: bmc", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(d.Payload()), `"endpoint_mode":"port_map"`) || !strings.Contains(string(d.Payload()), `"management_interface":"bmc"`) {
		t.Fatal("native management endpoint configuration was lost")
	}
}

func TestDatasetCanonicalIdentityAndPrivatePayload(t *testing.T) {
	d := parsedFixture(t)
	var object any
	// YAML and JSON are the same configuration irrespective of formatting.
	var marked map[string]any
	if err := json.Unmarshal(d.Payload(), &marked); err != nil {
		t.Fatal(err)
	}
	delete(marked, "metadata")
	raw, _ := json.MarshalIndent(marked, "", "  ")
	other, err := ParseDataset(raw)
	if err != nil || other.SHA256 != d.SHA256 {
		t.Fatalf("canonical identity differs: %v", err)
	}
	report, _ := json.Marshal(d)
	if strings.Contains(string(report), "keep-private") || !strings.Contains(string(d.Payload()), "keep-private") {
		t.Fatal("secret-bearing payload was lost or leaked into inventory")
	}
	copy := d.Payload()
	copy[0] = '!'
	if err := json.Unmarshal(d.Payload(), &object); err != nil {
		t.Fatal("Payload did not return a copy")
	}
}

func TestDatasetSelectionUsesContainmentAndDoesNotMutateSource(t *testing.T) {
	d := parsedFixture(t)
	selected, err := SelectRacks(d, nil)
	if err != nil || len(selected) != 2 || selected[1].Label != "switch-a" {
		t.Fatalf("expected only physical rack-a membership: %+v, %v", selected, err)
	}
	selected[1].Protocols[0].Port = 42
	again, _ := SelectRacks(d, nil)
	if again[1].Protocols[0].Port != 19001 {
		t.Fatal("selection mutated the parsed source")
	}
	for _, selection := range [][]string{{"missing"}, {"rack-a", "rack-a"}, {"*", "rack-a"}} {
		if _, err := SelectRacks(d, selection); err == nil {
			t.Fatalf("accepted invalid selection %v", selection)
		}
	}
	all, err := SelectRacks(d, []string{"*"})
	if err != nil || len(all) != 4 {
		t.Fatalf("expected all equipment: %+v, %v", all, err)
	}
}

func TestDatasetRejectsUnsafeOrAmbiguousInputs(t *testing.T) {
	cases := map[string]string{
		"empty":                "",
		"multiple documents":   fixture + "\n---\n{}",
		"duplicate mapping":    "equipment: []\nequipment: []",
		"invalid typed secret": "equipment: [{label: switch, type: thing, protocols: [{type: Redfish, address: 0.0.0.0, port: keep-private}]}]",
		"duplicate labels":     "equipment: [{label: a, type: rack}, {label: a, type: rack}]",
		"unknown reference":    "equipment: [{label: a, type: rack, container: missing}]",
		"cycle":                "equipment: [{label: a, type: rack, container: b}, {label: b, type: rack, container: a}]",
		"invalid children":     "equipment: [{label: a, type: rack, children: secret}]",
		"bad port":             strings.Replace(fixture, "port: 19001", "port: 0", 1),
		"conflicting listener": strings.Replace(fixture, "port: 19002", "port: 19001", 1),
		"path label":           strings.Replace(fixture, "switch-a", "../switch", 1),
		"nonfinite":            fixture + "cost: .inf\n",
		"tag":                  fixture + "secret: !custom value\n",
		"autostart":            fixture + "auto_start: true\n",
		"reserved marker":      fixture + "metadata: {description: 'DANTE dataset sha256:anything'}\n",
		"header routing":       strings.Replace(fixture, "port: 19001", "port: 19001, endpoint_mode: shared", 1),
		"loopback bind":        strings.Replace(fixture, "0.0.0.0", "127.0.0.1", 1),
		"link-local bind":      strings.Replace(fixture, "0.0.0.0", "169.254.1.1", 1),
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseDataset([]byte(input))
			if err == nil {
				t.Fatal("accepted invalid input")
			}
			if strings.Contains(err.Error(), "keep-private") {
				t.Fatal("input error leaked a protocol credential")
			}
		})
	}
}

func TestDatasetOptionalNVOSSurfaces(t *testing.T) {
	input := strings.Replace(fixture, "nmxc_port: 19301", "nmxc_port: 19301, nmxc: {enabled: false}, gnmi: {enabled: true, port: 19401}", 1)
	d, err := ParseDataset([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	wanted := strings.Join(requiredProtocols(d.Equipment[1].Protocols[1]), ",")
	if wanted != "NVUE,SSH/SFTP,gNMI" {
		t.Fatalf("incorrect optional surface requirements: %s", wanted)
	}
	selected, _ := SelectRacks(d, nil)
	*selected[1].Protocols[1].GNMI.Enabled = false
	again, _ := SelectRacks(d, nil)
	if !*again[1].Protocols[1].GNMI.Enabled {
		t.Fatal("selection mutated nested protocol options")
	}
}

func TestReadDatasetRejectsEscapingSymlink(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "equipment.yaml")
	if err := os.WriteFile(outside, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadDataset(root, "escape.yaml"); err == nil {
		t.Fatal("accepted a dataset outside the workspace")
	}
	if err := os.WriteFile(filepath.Join(root, "equipment.yaml"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadDataset(root, "equipment.yaml"); err != nil {
		t.Fatal(err)
	}
}
