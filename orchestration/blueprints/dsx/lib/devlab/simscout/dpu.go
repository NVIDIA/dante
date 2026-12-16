// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"context"
	"fmt"
	"net/netip"
)

// reportDPU persists the modeled PF assignment before acknowledging its version.
// A failed NICo call can retry the same observation after a sidecar restart.
func (r *Runtime) reportDPU(ctx context.Context, w *worker) error {
	id := map[string]any{"id": w.record.MachineID}
	config, err := w.rpc.Call(ctx, "GetManagedHostNetworkConfig", map[string]any{"dpu_machine_id": id})
	if err != nil {
		return err
	}
	dpu := w.host.DPU
	version := str(config["managed_host_config_version"])
	admin := obj(config["admin_interface"])
	if version == "" || str(config["host_interface_id"]) != dpu.ParentInterface || str(admin["ip"]) != dpu.ParentIP {
		return fmt.Errorf("DPU admin assignment does not match its enrolled host interface")
	}
	status := map[string]any{"network_config_version": version}
	iface := admin
	if config["use_admin_network"] != true {
		tenant := list(config["tenant_interfaces"])
		if len(tenant) != 1 {
			return fmt.Errorf("workshop DPU requires one physical tenant interface")
		}
		iface = obj(tenant[0])
		instance := obj(config["instance"])
		instanceID := str(obj(config["instance_id"])["value"])
		networkVersion := str(config["instance_network_config_version"])
		if instanceID == "" || instanceID != str(obj(instance["id"])["value"]) || networkVersion == "" || networkVersion != str(instance["network_config_version"]) || str(instance["config_version"]) == "" {
			return fmt.Errorf("inconsistent instance identity or version in tenant network assignment")
		}
		mode := str(config["network_virtualization_type"])
		if mode != "" && mode != "ETHERNET_VIRTUALIZER" {
			return fmt.Errorf("unsupported workshop tenant virtualizer %q", mode)
		}
		if iface["virtual_function_id"] != nil || (iface["function_type"] != nil && iface["function_type"] != "PHYSICAL_FUNCTION") || iface["network_security_group"] != nil || iface["ipv6_interface_config"] != nil || len(list(iface["addresses"])) > 1 {
			return fmt.Errorf("unsupported workshop tenant interface configuration")
		}
		if str(obj(iface["internal_uuid"])["value"]) == "" {
			return fmt.Errorf("tenant interface has no correlation UUID")
		}
		status["instance_id"] = config["instance_id"]
		status["instance_network_config_version"] = networkVersion
		status["instance_config_version"] = instance["config_version"]
	}
	addressConfig := iface
	if entries := list(iface["addresses"]); len(entries) == 1 {
		addressConfig = obj(entries[0])
	}
	address := str(addressConfig["ip"])
	prefix := str(addressConfig["interface_prefix"])
	if prefix == "" {
		prefix = str(addressConfig["prefix"])
	}
	ip, err := netip.ParseAddr(address)
	network, prefixErr := netip.ParsePrefix(prefix)
	if err != nil || !ip.Is4() || prefixErr != nil || !network.Contains(ip) {
		return fmt.Errorf("invalid IPv4 address or prefix for modeled DPU interface")
	}
	observed := map[string]any{"mac_address": dpu.ParentMAC, "addresses": []any{address}, "prefixes": []any{prefix}}
	if gateway := str(addressConfig["gateway"]); gateway != "" {
		observed["gateways"] = []any{gateway}
	}
	if uuid := obj(iface["internal_uuid"]); uuid != nil {
		observed["internal_uuid"] = uuid
	}
	status["interfaces"] = []any{observed}
	if digest(status) != digest(w.record.AppliedNetwork) {
		next := w.record
		next.AppliedNetwork = status
		if err := r.store.save(w.host, next); err != nil {
			return err
		}
		w.record = next
	}
	report := map[string]any{"dpu_machine_id": id, "dpu_agent_version": "dante-workshop/1", "dpu_health": map[string]any{"source": "dante-workshop-dpu", "successes": []any{map[string]any{"id": "stratumsim-device-running"}}}}
	for key, value := range w.record.AppliedNetwork {
		report[key] = value
	}
	_, err = w.rpc.Call(ctx, "RecordDpuNetworkStatus", report)
	return err
}
