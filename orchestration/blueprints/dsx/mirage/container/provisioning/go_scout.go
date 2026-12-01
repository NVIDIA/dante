// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/netip"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/simscout"
	miragetypes "github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
)

// prepareGoScout uses the same source-owned interface bindings as the native DPU
// agent. Host Scout is admitted to exactly one runtime; native config omits it.
func (c Client) prepareGoScout(ctx context.Context, r Request, p plan, declared map[string]map[string]any, interfaces map[string]string, ip string) (int, error) {
	if c.StartHostScouts != nil {
		return c.bootIncusScouts(ctx, r, p, interfaces)
	}
	return c.prepareGoAgents(ctx, r, p, declared, interfaces, ip, false)
}

func (c Client) bootIncusScouts(ctx context.Context, r Request, p plan, interfaces map[string]string) (int, error) {
	service, err := c.Kube.Get(ctx, r.Namespace, "service", "nico-pxe-external-80")
	if err != nil {
		return 0, err
	}
	spec := obj(service["spec"])
	ingress := array(obj(obj(service["status"])["loadBalancer"])["ingress"])
	if obj(spec["selector"])["app.kubernetes.io/name"] != "nico-pxe" || len(ingress) != 1 {
		return 0, fmt.Errorf("expected the site's NICo PXE load balancer")
	}
	address, err := netip.ParseAddr(str(obj(ingress[0])["ip"]))
	if err != nil || !address.Is4() || !address.IsGlobalUnicast() {
		return 0, fmt.Errorf("site PXE service has no assigned IPv4 address")
	}
	secret, err := c.Kube.Get(ctx, r.Namespace, "secret", r.CoreCASecret)
	if err != nil {
		return 0, err
	}
	ca, err := base64.StdEncoding.DecodeString(str(obj(secret["data"])["ca.crt"]))
	if err != nil || len(ca) == 0 {
		return 0, fmt.Errorf("missing site CA for upstream Scout bootstrap")
	}
	var hosts []miragetypes.ScoutBoot
	for _, d := range p.Devices {
		if isCompute(d.Kind) {
			if interfaces[d.HostIP] == "" {
				return 0, fmt.Errorf("missing NICo boot interface for %s", d.Label)
			}
			hosts = append(hosts, miragetypes.ScoutBoot{Host: d.Label, Serial: d.Serial, MAC: d.HostMAC, InterfaceID: interfaces[d.HostIP]})
		}
	}
	if len(hosts) == 0 {
		return 0, fmt.Errorf("no selected hosts to boot")
	}
	if err := c.StartHostScouts(ctx, address.String(), fmt.Sprintf("%x", sha256.Sum256(ca)), hosts); err != nil {
		return 0, err
	}
	return len(hosts), nil
}

func (c Client) prepareGoAgents(ctx context.Context, r Request, p plan, declared map[string]map[string]any, interfaces map[string]string, ip string, dpus bool) (int, error) {
	image := r.GoScoutImage
	port := "8092"
	if dpus {
		image = r.DPUAgentImage
		port = "8093"
	}
	if image == "" {
		return 0, nil
	}
	yes := true
	config := simscout.Config{ProbeImage: image, Simulation: &yes, Endpoint: "https://" + r.CoreService + "." + r.Namespace + ".svc.cluster.local:1079", CAFile: "/trust/core-ca.pem", HardwareURL: hardwareFleetURL(p), CatalogTag: r.ValidationCatalogTag}
	inventory, e := c.request(ctx, http.MethodGet, p.Simulator.APIURL+"/api/v1/datacenter/inventory", nil)
	if e != nil {
		return 0, e
	}
	observed := obj(obj(inventory["data"])["inventory"])
	generation, valid := observed["deployment_generation"].(float64)
	if obj(inventory["data"])["loaded"] != true || !valid || generation < 1 || generation > 9007199254740991 || generation != float64(uint64(generation)) {
		return 0, fmt.Errorf("hardware inventory has no stable accepted generation")
	}
	config.HardwareGeneration = uint64(generation)
	config.HardwareRevision = str(observed["static_revision"])
	parents := map[string]device{}
	machineIDs := map[string]string{}
	if dpus {
		for _, dev := range p.Devices {
			parents[dev.Label] = dev
		}
		reply, err := c.RPC(ctx, "FindInterfaces", map[string]any{})
		if err != nil {
			return 0, err
		}
		for _, raw := range array(reply["interfaces"]) {
			it := obj(raw)
			for _, a := range array(it["address"]) {
				machineIDs[str(a)] = str(obj(it["machineId"])["id"])
			}
		}
	}
	for _, d := range p.Devices {
		if d.HostIP == "" || (d.Parent != "") != dpus {
			continue
		}
		iface := interfaces[d.HostIP]
		if iface == "" {
			return 0, fmt.Errorf("Go Scout requires the source-owned host interface for %s", d.Label)
		}
		authored := declared[d.Label]
		if dpus {
			parent := parents[d.Parent]
			id := machineIDs[d.IP]
			if id == "" || machineIDs[d.HostIP] != id || interfaces[parent.HostIP] == "" {
				return 0, fmt.Errorf("DPU %s has no matching owned source and parent", d.Label)
			}
			dmi := obj(authored["dmi"])
			payload := map[string]any{"machine_interface_id": map[string]any{"value": iface}, "create_machine": false, "discovery_reporter": "MACHINE_DISCOVERY_REPORTER_DPU_AGENT", "discovery_reporter_version": "dante-workshop/1", "info": map[string]any{"machine_arch": "AARCH64", "machine_type": "aarch64", "dmi_data": map[string]any{"board_name": "BlueField SoC", "product_name": dmi["product_name"], "sys_vendor": "NVIDIA", "product_serial": d.Serial, "board_serial": "Unspecified Base Board Serial Number", "chassis_serial": "Unspecified Chassis Board Serial Number"}, "network_interfaces": []any{map[string]any{"mac_address": d.HostMAC}}, "dpu_info": map[string]any{"factory_mac_address": parent.HostMAC}}}
			config.Hosts = append(config.Hosts, simscout.Host{Label: d.Label, SourceIP: d.HostIP, InterfaceID: iface, Serial: d.Serial, MAC: d.HostMAC, Discovery: payload, DPU: &simscout.DPUIdentity{MachineID: id, ParentIP: parent.HostIP, ParentMAC: parent.HostMAC, ParentInterface: interfaces[parent.HostIP]}})
			continue
		}
		hardware := obj(authored["hardware"])
		arch := "AARCH64"
		if hardware["architecture"] == "x86_64" {
			arch = "X86_64"
		}
		payload, e := stratumsim.SimulatedScoutDiscovery(stratumsim.StratumSIMNICoIdentity{ChassisSerialNumber: d.Serial, ExpectedSerialNumber: d.Serial, HostMACAddress: d.HostMAC, MachineArchitecture: arch, ProductName: str(authored["type"])}, iface)
		if e != nil {
			return 0, e
		}
		info := obj(payload["info"])
		cpus := []any{}
		for _, raw := range array(hardware["cpus"]) {
			cpu := obj(raw)
			cpus = append(cpus, map[string]any{"model": cpu["model"], "vendor": cpu["vendor"], "sockets": cpu["sockets"], "cores": cpu["cores_per_socket"], "threads": cpu["threads_per_socket"]})
		}
		if len(cpus) > 0 {
			info["cpu_info"] = cpus
		}
		memory := []any{}
		for _, raw := range array(hardware["memory"]) {
			m := obj(raw)
			count, _ := m["count"].(float64)
			if count == 0 {
				count = 1
			}
			if count > 256 {
				return 0, fmt.Errorf("memory inventory exceeds sidecar bound")
			}
			for i := 0; i < int(count); i++ {
				memory = append(memory, map[string]any{"size_mb": m["size_mib"], "mem_type": m["memory_type"]})
			}
		}
		if len(memory) > 0 {
			info["memory_devices"] = memory
		}
		config.Hosts = append(config.Hosts, simscout.Host{Label: d.Label, SourceIP: d.HostIP, InterfaceID: iface, Serial: d.Serial, MAC: d.HostMAC, Discovery: payload})
	}
	if dpus && len(config.Hosts) == 0 {
		return 0, nil
	}
	if err := config.Validate(); err != nil {
		return 0, err
	}
	if !dpus {
		if err := c.ensureGoScoutCatalog(ctx, r); err != nil {
			return 0, err
		}
	}
	wanted := map[string]bool{}
	for _, h := range config.Hosts {
		wanted[h.Label] = true
	}
	base := "http://" + ip + ":" + port
	if _, e := c.request(ctx, http.MethodPost, base+"/config", config); e != nil {
		return 0, e
	}
	for {
		reply, e := c.request(ctx, http.MethodGet, base+"/status", nil)
		if e != nil {
			return 0, e
		}
		sessions := array(obj(reply["data"])["sessions"])
		seen := map[string]bool{}
		count := 0
		for _, raw := range sessions {
			s := obj(raw)
			label := str(s["equipment"])
			if seen[label] || !wanted[label] {
				return 0, fmt.Errorf("duplicate Go Scout session")
			}
			seen[label] = true
			if s["session_stage"] == "unknown" || s["session_stage"] == "rejected" {
				return 0, fmt.Errorf("Go Scout %s requires reconciliation: %s", label, str(s["last_error"]))
			}
			if s["session_stage"] == "succeeded" && s["credential_state"] == "valid" && str(s["machine_id"]) != "" {
				count++
			}
		}
		if count == len(config.Hosts) && len(sessions) == len(config.Hosts) {
			return count, nil
		}
		select {
		case <-ctx.Done():
			return count, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}
func hardwareFleetURL(p plan) string {
	return "http://" + p.Simulator.Name + "-fleet-runtime." + p.Simulator.Namespace + ".svc.cluster.local:8088"
}

func (c Client) ensureGoScoutCatalog(ctx context.Context, r Request) error {
	const name = "DANTE simulated device runtime"
	catalog, e := c.RPC(ctx, "GetMachineValidationTests", map[string]any{"custom_tags": []string{r.ValidationCatalogTag}})
	if e != nil {
		return e
	}
	tests := array(catalog["tests"])
	var id, version string
	if len(tests) > 0 {
		t := obj(tests[0])
		plugin := obj(t["plugin"])
		// Native Scouts query by system SKU. An empty supported-platforms list
		// excludes this tag-selected simulator probe from every native SKU lookup.
		if r.SharedSiteAgentNamespace != "" && len(array(t["supportedPlatforms"])) != 0 {
			return fmt.Errorf("simulation validation test also targets physical platforms")
		}
		if len(tests) != 1 || t["name"] != name || plugin["image"] != r.GoScoutImage || plugin["type"] != "container" {
			return fmt.Errorf("simulation validation catalog conflicts with existing tests")
		}
		id, version = str(t["testId"]), str(t["version"])
		if t["verified"] == true && t["isEnabled"] == true {
			return nil
		}
	} else {
		v, err := c.RPC(ctx, "AddMachineValidationTest", map[string]any{"name": name, "description": "Simulation-only: verify the selected StratumSIM device runtime in the Scout container", "contexts": []string{"Discovery", "Cleanup", "OnDemand"}, "custom_tags": []string{r.ValidationCatalogTag}, "read_only": true, "timeout": 30, "plugin": map[string]any{"type": "container", "image": r.GoScoutImage, "entrypoint": []string{"/usr/local/bin/dsx-scout", "probe", "device-running"}, "parameters_json": `{"simulation":true,"probe":"device-running"}`}})
		if err != nil {
			return err
		}
		id, version = str(v["testId"]), str(v["version"])
	}
	if id == "" || version == "" {
		return fmt.Errorf("simulation plugin revision identity missing")
	}
	if _, e = c.RPC(ctx, "MachineValidationTestVerfied", map[string]any{"test_id": id, "version": version}); e != nil {
		return e
	}
	_, e = c.RPC(ctx, "MachineValidationTestEnableDisableTest", map[string]any{"test_id": id, "version": version, "is_enabled": true})
	return e
}
