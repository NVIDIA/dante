// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"context"
	"testing"
)

func TestWorkshopTenantPFReconcilesAndReturnsToAdmin(t *testing.T) {
	r, _ := setup(t, 1)
	w := r.workers[0]
	w.record.MachineID = "fm100ds1"
	w.host.DPU = &DPUIdentity{MachineID: w.record.MachineID, ParentIP: "10.0.0.9", ParentMAC: "02:00:00:00:00:19", ParentInterface: "pf-uuid"}
	instance := map[string]any{"id": map[string]any{"value": "instance-1"}, "config_version": "os1", "network_config_version": "net1"}
	iface := map[string]any{"ip": "10.222.0.3", "interface_prefix": "10.222.0.3/32", "internal_uuid": map[string]any{"value": "if-uuid"}}
	config := map[string]any{
		"managed_host_config_version": "host1", "host_interface_id": "pf-uuid", "admin_interface": map[string]any{"ip": "10.0.0.9", "prefix": "10.0.0.0/24"},
		"instance_id": instance["id"], "instance": instance, "instance_network_config_version": "net1", "tenant_interfaces": []any{iface},
	}
	var reports []map[string]any
	w.rpc = fakeRPC{func(_ context.Context, method string, payload map[string]any) (map[string]any, error) {
		switch method {
		case "GetManagedHostNetworkConfig":
			return config, nil
		case "RecordDpuNetworkStatus":
			reports = append(reports, payload)
			return nil, nil
		default:
			t.Fatalf("unexpected DPU RPC %s", method)
			return nil, nil
		}
	}}
	if err := r.reportDPU(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	status := reports[0]
	observed := obj(list(status["interfaces"])[0])
	if status["instance_config_version"] != "os1" || status["instance_network_config_version"] != "net1" || obj(status["instance_id"])["value"] != "instance-1" || list(observed["addresses"])[0] != iface["ip"] || obj(observed["internal_uuid"])["value"] != "if-uuid" {
		t.Fatalf("tenant observation did not match the applied PF: %v", status)
	}
	config["instance_network_config_version"] = "net2"
	if err := r.reportDPU(context.Background(), w); err == nil {
		t.Fatal("acknowledged an inconsistent network version")
	}
	config["instance_network_config_version"] = "net1"
	iface["virtual_function_id"] = 0
	if err := r.reportDPU(context.Background(), w); err == nil {
		t.Fatal("accepted a virtual function")
	}
	config["use_admin_network"] = true
	delete(config, "tenant_interfaces")
	delete(config, "instance")
	delete(config, "instance_id")
	if err := r.reportDPU(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	if len(reports) != 2 || reports[1]["instance_id"] != nil || w.record.AppliedNetwork["instance_network_config_version"] != nil {
		t.Fatal("admin reconciliation retained the tenant assignment")
	}
}
