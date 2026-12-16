// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootReceiptMatchesCurrentProvisioning(t *testing.T) {
	r, _ := setup(t, 1)
	w := r.workers[0]
	w.host.DPU = &DPUIdentity{MachineID: "enrolled"}
	w.record.MachineID = "enrolled"
	w.record.Stage = "succeeded"
	w.record.Certificate = []byte("valid")
	w.publish()
	const name = "node-test-device-test"
	const serial = "SIM-0"
	uid := "current"
	cfg := func() string { return "bfcfg/dpf_" + name + "_" + uid }
	file := filepath.Join(t.TempDir(), "images.json")
	n := nodeBinding{Name: name, Device: "device-test", Cluster: "tenant", BFB: "bundle", UEFI: "A", BSP: "B"}
	v := &virtualNodes{nodeConfig: nodeConfig{Devices: map[string]nodeBinding{serial: n}}, imagesFile: file}
	publish := func() string {
		id := fmt.Sprintf("dsx-image-%x", sha256.Sum256([]byte(serial+"\nregistry/bfb/??dpf-bundle.bfb,"+cfg()+"?/bfb-to-install")))
		raw, _ := json.Marshal(map[string]string{serial: id})
		if err := os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return id
	}
	task := publish()
	boot := func(selected string, want int) simulatedBoot {
		req := httptest.NewRequest("POST", "/simulated-boot", strings.NewReader(fmt.Sprintf(`{"task":%q,"serial":%q}`, task, selected)))
		req.RemoteAddr = "127.0.0.1:3333"
		out := httptest.NewRecorder()
		r.boot(out, req)
		if out.Code != want {
			t.Fatalf("boot returned %d: %s", out.Code, out.Body.String())
		}
		var receipt simulatedBoot
		if want == 200 {
			if err := json.Unmarshal(out.Body.Bytes(), &receipt); err != nil {
				t.Fatal(err)
			}
		}
		return receipt
	}
	old := boot(serial, 200)
	r.nodes = v
	updated := boot(serial, 200)
	if updated.Started != old.Started || updated.UEFI != "A" || updated.BSP != "B" || boot(serial, 200) != updated {
		t.Fatal("retained boot timestamp or versions changed unexpectedly")
	}
	uid = "replacement"
	publish()
	boot(serial, 409)
	boot("unrelated", 404)
}

func TestKubeletManagedBootNeedsNoNodeCredentials(t *testing.T) {
	r, _ := setup(t, 1)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.ConfigureVirtualNodes(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := r.nodeBindings(); err != errNodeBindingsPending {
		t.Fatalf("cold projection returned %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"Fleet":"dev","KubeletManaged":true,"Devices":{"SIM-0":{"Name":"node-test"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	nodes, err := r.nodeBindings()
	if err != nil {
		t.Fatal(err)
	}
	if !nodes.KubeletManaged || nodes.tenantAPI.client != nil {
		t.Fatal("agent initialized a tenant status writer")
	}
}
