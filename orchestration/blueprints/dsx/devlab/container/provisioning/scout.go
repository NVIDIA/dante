// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"io"
	"net/http"
	"time"
)

type scoutHTTPError struct {
	Status int
	Body   []byte
}

func (e *scoutHTTPError) Error() string {
	return fmt.Sprintf("the Scout API returned HTTP %d", e.Status)
}

func (c Client) request(ctx context.Context, method, url string, payload any) (map[string]any, error) {
	var body io.Reader
	if payload != nil {
		b, e := json.Marshal(payload)
		if e != nil {
			return nil, e
		}
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, url, body)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := c.HTTP.Do(req)
	if e != nil {
		return nil, fmt.Errorf("the Scout API request failed; inspect persisted state before retry")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 8192))
		return nil, &scoutHTTPError{Status: res.StatusCode, Body: body}
	}
	var out map[string]any
	e = json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&out)
	if e != nil {
		return nil, fmt.Errorf("invalid Scout API response")
	}
	return out, nil
}

func (c Client) loadScoutConfig(ctx context.Context, url string, payload any) (map[string]any, error) {
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) <= 0 {
		return nil, fmt.Errorf("scout configuration submission requires an active workflow deadline")
	}
	// Loading a fleet admits its sessions before replying. The ordinary short
	// read timeout can interrupt this operation after only part of the fleet.
	client := *c.HTTP
	client.Timeout = min(time.Until(deadline), time.Hour)
	if transport, ok := client.Transport.(*http.Transport); ok {
		copyTransport := transport.Clone()
		copyTransport.ResponseHeaderTimeout = client.Timeout
		client.Transport = copyTransport
		defer copyTransport.CloseIdleConnections()
	}
	c.HTTP = &client
	return c.request(ctx, http.MethodPost, url, payload)
}

// scoutPodIP excludes terminal maintenance Jobs that retain the fleet label.
// Multiple live Pods remain an error: they must not share the agent journal.
func scoutPodIP(pods map[string]any) (string, error) {
	active := []map[string]any{}
	for _, value := range array(pods["items"]) {
		pod := obj(value)
		phase := str(obj(pod["status"])["phase"])
		if obj(pod["metadata"])["deletionTimestamp"] == nil && phase != "Succeeded" && phase != "Failed" {
			active = append(active, pod)
		}
	}
	if len(active) != 1 {
		return "", fmt.Errorf("expected one active Core Pod for source-bound Scout")
	}
	ip := str(obj(active[0]["status"])["podIP"])
	if ip == "" {
		return "", fmt.Errorf("the Core Pod has no address")
	}
	return ip, nil
}

func (c Client) scout(ctx context.Context, r Request, p plan) (int, error) {
	r = sourceNetworkDefaults(r)
	dataset, err := api.ReadDataset(r.Workspace, r.DatasetFile)
	if err != nil {
		return 0, err
	}
	var source map[string]any
	if err := json.Unmarshal(dataset.Payload(), &source); err != nil {
		return 0, err
	}
	declared := map[string]map[string]any{}
	for _, raw := range array(source["equipment"]) {
		e := obj(raw)
		declared[str(e["label"])] = e
	}
	raw, e := c.Kube.Kubectl(ctx, nil, "-n", r.Namespace, "get", "pods", "-l", "dante.nvidia.com/simulator-fleet="+r.Name, "-o", "json")
	if e != nil {
		return 0, e
	}
	var pods map[string]any
	if json.Unmarshal(raw, &pods) != nil {
		return 0, fmt.Errorf("invalid Core Pod response")
	}
	ip, e := scoutPodIP(pods)
	if e != nil {
		return 0, e
	}
	base := "http://" + ip + ":8088"
	expected := map[string]bool{}
	expectedRoles := map[string]string{}
	equipment := []any{}
	interfaceIDs := map[string]string{}
	for _, d := range p.Devices {
		if d.Parent != "" || r.GoScoutImage != "" {
			got, err := c.RPC(ctx, "FindInterfaces", map[string]any{})
			if err != nil {
				return 0, err
			}
			for _, raw := range array(got["interfaces"]) {
				i := obj(raw)
				for _, address := range array(i["address"]) {
					interfaceIDs[str(address)] = str(obj(i["id"])["value"])
				}
			}
			break
		}
	}
	goRegistered, e := c.prepareGoScout(ctx, r, p, declared, interfaceIDs, ip)
	if e != nil {
		return 0, e
	}
	if c.StartHostScouts != nil && r.RedfishProviders["dpu-bmc"] == "rust" {
		// DPF owns the agent in the Incus worker; NICo ownership and DPF
		// ingestion are verified by the caller after the real host enrolls.
		return goRegistered, nil
	}
	if r.DPUAgentImage != "" {
		// NICo Site Explorer owns DPU OOB interfaces based on authenticated
		// Redfish inventory. Refresh older reports that predate the OOB link.
		observed, err := c.RPC(ctx, "FindInterfaces", map[string]any{})
		if err != nil {
			return 0, err
		}
		owners := map[string]string{}
		for _, raw := range array(observed["interfaces"]) {
			i := obj(raw)
			for _, a := range array(i["address"]) {
				owners[str(a)] = str(obj(i["machineId"])["id"])
			}
		}
		for _, d := range p.Devices {
			if d.Parent != "" && owners[d.HostIP] == "" {
				if _, err = c.RPC(ctx, "RefreshEndpointReport", map[string]any{"ip_address": d.IP}); err != nil {
					return 0, fmt.Errorf("refresh DPU %s Redfish report: %w", d.Label, err)
				}
			}
		}
		if err = c.waitOwnership(ctx, p); err != nil {
			return 0, err
		}
		count, err := c.prepareGoAgents(ctx, r, p, declared, interfaceIDs, ip, true)
		return goRegistered + count, err
	}
	hosts := map[string]device{}
	for _, d := range p.Devices {
		hosts[d.Label] = d
	}
	for _, d := range p.Devices {
		if d.HostIP == "" {
			continue
		}
		if r.GoScoutImage == "" || d.Parent != "" {
			expected[d.Label] = true
		}
		pairedNative := str(declared[d.Label]["type"]) == "bluefield-dpu" && str(declared[d.Parent]["type"]) == "gb200-compute-tray"
		agent := map[string]any{"role": "scout", "service": "workshop-core", "source_interface": "host"}
		network := "fleet-scout"
		if d.Parent != "" {
			network = "fleet-dpu"
		} else if sourceSegment(d, p.Devices) == "ADMIN" {
			network = "fleet-admin"
		}
		interfaces := []any{map[string]any{"id": "host", "kind": "boot", "network": network, "mac": d.HostMAC, "assignment": map[string]any{"type": "static", "address": d.HostIP}}}
		product := "Simulated compute tray"
		if d.Parent != "" {
			hostID, dpuID := interfaceIDs[hosts[d.Parent].HostIP], interfaceIDs[d.HostIP]
			if hostID == "" || dpuID == "" {
				return 0, fmt.Errorf("DPU %s requires discovered host and DPU interface IDs", d.Label)
			}
			agent["role"], agent["host_interface_id"], agent["machine_interface_id"] = "dpu", hostID, dpuID
			agent["admin_interface"] = "host-admin"
			if !pairedNative {
				agent["factory_mac_interface"] = "host"
			}
			if r.InstanceServicesEnabled != nil && *r.InstanceServicesEnabled {
				agent["instance_services_address"] = d.HostIP + ":7777"
			}
			interfaces = append(interfaces, map[string]any{"id": "host-admin", "network": "fleet-admin", "mac": syntheticMAC("dpu-admin", d.Label), "assignment": map[string]any{"type": "none"}})
			product = "Simulated BlueField DPU"
		}
		if r.GoScoutImage != "" && d.Parent == "" {
			agent = nil
		} else {
			expectedRoles[d.Label] = str(agent["role"])
		}
		item := map[string]any{"label": d.Label, "name": d.Label, "type": "load-simulator", "protocols": []any{}, "management_interfaces": interfaces, "dmi": map[string]any{"board_name": "StratumSIM", "product_name": product, "system_vendor": "NVIDIA", "product_serial": d.Serial}, "forge_agent": agent}
		if d.Parent != "" {
			// NICo's BMC-first DPU identity includes the native libudev sentinel
			// serials. Scout must report the same tuple to authenticate that DPU.
			dmi := obj(item["dmi"])
			dmi["board_name"] = "BlueField SoC"
			dmi["product_name"] = "BlueField DPU"
			if authoredProduct := str(obj(declared[d.Label]["dmi"])["product_name"]); authoredProduct != "" {
				dmi["product_name"] = authoredProduct
			}
			dmi["board_serial"] = "Unspecified Base Board Serial Number"
			dmi["chassis_serial"] = "Unspecified Chassis Board Serial Number"
		}
		// Retain the physical pair so the native DPU agent derives its factory
		// MAC from the host PF, while its source remains the distinct DPU OOB NIC.
		if pairedNative || (str(declared[d.Label]["type"]) == "gb200-compute-tray" && len(array(declared[d.Label]["attachments"])) > 0) {
			item["type"] = declared[d.Label]["type"]
			rack := str(declared[d.Label]["container"])
			if str(declared[rack]["type"]) != "gb200-nvl72-rack" {
				return 0, fmt.Errorf("native GB200 agent requires its declared rack container: %s", d.Label)
			}
			item["container"] = rack
			if attachments := declared[d.Label]["attachments"]; attachments != nil {
				item["attachments"] = attachments
			}
		}
		for _, field := range []string{"hardware", "storage_media"} {
			if value, exists := declared[d.Label][field]; exists {
				item[field] = value
			}
		}
		equipment = append(equipment, item)
	}
	equipment, err = physicalAgentEquipment(source, equipment, p.Devices)
	if err != nil {
		return 0, err
	}

	status, e := c.request(ctx, "GET", base+"/api/v1/forge-agent/status", nil)
	if e != nil {
		return 0, e
	}
	if len(array(obj(status["data"])["unsupported_sessions"])) > 0 {
		return 0, fmt.Errorf("the Scout contains unsupported saved sessions; admission was not replayed")
	}
	sessions := array(obj(status["data"])["sessions"])
	markerName := r.Name + "-enrollment"
	marker, e := c.Kube.Get(ctx, r.Namespace, "configmap", markerName)
	if e != nil {
		return 0, e
	}
	if e = own(marker, r); e != nil {
		return 0, e
	}
	config := map[string]any{"name": "DANTE simulator fleet " + r.Name, "version": "1.0", "metadata": map[string]any{"datacenter_id": r.Name, "datacenter_name": r.Name, "location": "Synthetic workshop", "version": "1.0", "last_updated": "2026-10-28T00:00:00Z", "description": "Synthetic host and DPU agent fleet"}, "forge_services": []any{map[string]any{"label": "workshop-core", "endpoint": "https://" + r.CoreService + "." + r.Namespace + ".svc.cluster.local:1079", "root_ca_path": "/trust/core-ca.pem"}}, "management_networks": []any{map[string]any{"label": "fleet-scout", "family": "ipv4", "cidr": r.HostNetwork}, map[string]any{"label": "fleet-admin", "family": "ipv4", "cidr": r.AdminNetwork}, map[string]any{"label": "fleet-dpu", "family": "ipv4", "cidr": r.DPUOSNetwork}}, "equipment": equipment}
	payload, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return 0, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	evidenceName := r.Name + "-scout-" + digest[:12] + ".json"
	if err = privateOutput(r.Workspace, evidenceName, payload); err != nil {
		return 0, err
	}
	log.Notice("Prepared private Scout submission: " + evidenceName)
	restarted, err := c.prepareScoutBootstrap(ctx, r, p, payload, marker, sessions, expectedRoles)
	if err != nil {
		return 0, err
	}
	if restarted {
		registered := 0
		observe := func(rpc nico.SimulatorRPC) error {
			c.RPC = rpc
			var err error
			registered, err = c.scout(ctx, r, p)
			return err
		}
		if c.WithFreshRPC != nil {
			err = c.WithRPCReady(ctx, observe)
		} else {
			err = observe(c.RPC)
		}
		return registered, err
	}
	marker, e = c.Kube.Get(ctx, r.Namespace, "configmap", markerName)
	if e != nil {
		return 0, e
	}
	if e := c.verifyScoutGeneration(ctx, base, sessions); e != nil {
		return 0, e
	}

	if len(sessions) == 0 {
		if marker == nil || obj(marker["data"])["phase"] != "prepared" || obj(marker["data"])["fingerprint"] != p.Fingerprint || obj(marker["data"])["config_sha256"] != digest {
			return 0, fmt.Errorf("prior Scout submission has no sessions; inspect persistent Scout state before explicit recovery, registration was not replayed")
		}
		if _, e = c.request(ctx, http.MethodPut, base+"/api/v1/settings", map[string]any{"http_api_request_timeout_secs": min(r.TimeoutSeconds, 3600)}); e != nil {
			return 0, fmt.Errorf("could not configure the owned Scout server's fleet submission deadline: %w", e)
		}
		obj(marker["data"])["phase"] = "submitting"
		// The prepared startup restores no missing agents. Only this conditional
		// transition may authorize the first HTTP admission. A lost reply remains
		// submitting, so an uncertain registration cannot be replayed.
		data, _ := json.Marshal(marker)
		if _, e = c.Kube.Kubectl(ctx, data, "replace", "-f", "-"); e != nil {
			return 0, e
		}

		response, e := c.loadScoutConfig(ctx, base+"/api/v1/config/load", config)
		if e != nil {
			var responseError *scoutHTTPError
			if errors.As(e, &responseError) {
				// Keep bounded failure evidence beside the private source payload, never
				// in task results or logs where a validator might echo request values.
				diagnostic, _ := json.MarshalIndent(map[string]any{"status": responseError.Status, "response": string(responseError.Body)}, "", "  ")
				if writeErr := privateOutput(r.Workspace, evidenceName+".error.json", diagnostic); writeErr != nil {
					return 0, writeErr
				}
				return 0, fmt.Errorf("%w; inspect private %s.error.json and live sessions before recovery", e, evidenceName)
			}
			return 0, e
		}
		if response["success"] != true {
			return 0, fmt.Errorf("the Scout configuration was not accepted; inspect persisted state before retry")
		}
	} else if marker == nil || obj(marker["data"])["fingerprint"] != p.Fingerprint {
		return 0, fmt.Errorf("existing Scout sessions do not have this deployment's enrollment marker")
	}
	for {
		status, e = c.request(ctx, "GET", base+"/api/v1/forge-agent/status", nil)
		if e != nil {
			return 0, e
		}
		data := obj(status["data"])
		if len(array(data["unsupported_sessions"])) > 0 {
			return 0, fmt.Errorf("the Scout image does not support the selected fleet")
		}
		sessions = array(data["sessions"])
		seen := map[string]bool{}
		succeeded := 0
		for _, raw := range sessions {
			s := obj(raw)
			label := str(s["equipment"])
			if !expected[label] || seen[label] {
				return 0, fmt.Errorf("the Scout returned an unexpected or duplicate session")
			}
			seen[label] = true
			if s["role"] != expectedRoles[label] || s["session_stage"] == "rejected" || s["session_stage"] == "unknown" || s["session_stage"] == "pre_send_failed" || s["action_state"] == "unknown" || s["action_state"] == "rejected" {
				return 0, fmt.Errorf("the Scout failed for %s; inspect simulator logs; no registration replayed", label)
			}
			if s["session_stage"] == "succeeded" && s["credential_state"] == "valid" && str(s["machine_id"]) != "" {
				succeeded++
			}
		}
		log.Notice(fmt.Sprintf("Simulator Scout: %d/%d registered with machine certificates; Ready is not verified", succeeded, len(expected)))
		if succeeded == len(expected) {
			if err := c.verifyScoutGeneration(ctx, base, sessions); err != nil {
				return 0, err
			}
			if err := c.startScoutModels(ctx, base, equipment); err != nil {
				return 0, err
			}
			return succeeded + goRegistered, nil
		}
		select {
		case <-ctx.Done():
			return succeeded, ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
}

// Connect reconciles networking and expected bindings before allowing the
// selected Scout agents to run. Each host has one control-loop owner; the Go
// runtime explicitly models cleanup and validation for synthetic devices.
func (c Client) Connect(ctx context.Context, r Request, s stratumsim.Result) (Result, error) {
	r = sourceNetworkDefaults(r)
	result := Result{SiteID: r.SiteID, Planned: c.DryRun}
	if e := ValidateRequest(r, s, c.DryRun); e != nil {
		return result, e
	}
	if c.DryRun {
		result.Devices = len(s.Devices)
		return result, nil
	}
	if c.Kube == nil || c.HTTP == nil || c.RPC == nil {
		return result, fmt.Errorf("fleet enrollment requires cluster, HTTP and authenticated Core clients")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(r.TimeoutSeconds)*time.Second)
	defer cancel()
	requireDPF := r.RequireDPFIngestion != nil && *r.RequireDPFIngestion
	if requireDPF {
		version, err := c.RPC(ctx, "Version", map[string]any{"display_config": true})
		if err != nil {
			return result, fmt.Errorf("read Core runtime DPF configuration: %w", err)
		}
		if obj(version["runtimeConfig"])["dpfEnabled"] != true {
			return result, fmt.Errorf("Core %s/%s does not report DPF enabled; native DPF ingestion requires a DPF-enabled Core before workshop enrollment", r.Namespace, r.CoreService)
		}
	}
	p, e := c.initialPlan(ctx, r, s)
	if e != nil {
		return result, e
	}
	if s.EndpointMode == "metadata" || s.EndpointMode == "static" {
		if c.StartHostScouts == nil || c.PrepareChassis == nil || r.RedfishProviders["dpu-bmc"] != "rust" {
			return result, fmt.Errorf("metadata handoff requires Incus chassis, host Scouts and DPF-owned DPU agents")
		}
		for _, d := range p.Devices {
			if !directBMC(r, d) || (d.NVOSIP != "" && !directNVOS(r, d)) {
				return result, fmt.Errorf("equipment %s requires a tray-local endpoint after metadata handoff", d.Label)
			}
		}
	}
	result.Devices = len(p.Devices)
	for _, d := range p.Devices {
		if d.HostIP != "" {
			result.Machines++
		}
	}
	dep, config, e := c.preflight(ctx, r, p)
	if e != nil {
		return result, e
	}
	rms, e := c.preflightRMS(ctx, r, p)
	if e != nil {
		return result, e
	}
	creates, updates, e := c.enrollmentPlan(ctx, r, p)
	if e != nil {
		return result, e
	}
	hasNodeAccess, e := c.nodeAccessAvailable(ctx, r, dep)
	if e != nil {
		return result, e
	}
	if c.PrepareChassis != nil {
		pairs, err := chassisPairs(p)
		if err != nil {
			return result, err
		}
		devices := rackDevices(p)
		if err := c.configureEndpoints(ctx, r, &p, pairs, devices); err != nil {
			return result, err
		}
		// Native DPU workers send DHCP as soon as PrepareChassis starts them.
		// Commit all fixed bindings first so the first lease uses the equipment IP.
		if c.StartHostScouts != nil && r.RedfishProviders["dpu-bmc"] == "rust" {
			if err := c.enroll(ctx, creates, updates); err != nil {
				return result, err
			}
		}
		p.ChassisRelays, err = c.PrepareChassis(ctx, pairs, devices)
		if err != nil {
			return result, err
		}
	}
	if e = c.install(ctx, r, p, dep, config); e != nil {
		return result, e
	}
	if e = c.installRMS(ctx, r, p, rms); e != nil {
		return result, e
	}
	enroll := func(rpc nico.SimulatorRPC) error {
		c.RPC = rpc
		// The runtime rollout may replace the Core pod behind a persistent
		// gRPC channel. Observe the replacement before any enrollment write.
		fresh, err := c.makePlan(ctx, r, s)
		if err != nil {
			return err
		}
		if fresh.Fingerprint != p.Fingerprint {
			return fmt.Errorf("simulator identity changed during runtime rollout")
		}
		creates, updates, err = c.enrollmentPlan(ctx, r, fresh)
		if err != nil {
			return err
		}
		if err = c.enroll(ctx, creates, updates); err != nil {
			return err
		}
		if err = c.reconcileFactoryCredentials(ctx, r, fresh); err != nil {
			return err
		}
		if err = c.waitBootstrapOwnership(ctx, fresh); err != nil {
			return err
		}
		if err = c.applyDPFServiceProfile(ctx, r, fresh); err != nil {
			return err
		}
		result.Registered, err = c.scout(ctx, r, fresh)
		if err == nil {
			err = c.waitOwnership(ctx, fresh)
		}
		return err
	}
	if e = c.WithRPCReady(ctx, enroll); e != nil {
		return result, e
	}
	if !hasNodeAccess {
		if e = c.waitForNodeAccess(ctx, r); e != nil {
			return result, e
		}
	}
	if requireDPF || (r.WaitReady != nil && *r.WaitReady) {
		e = c.WithRPCReady(ctx, func(rpc nico.SimulatorRPC) error {
			c.RPC = rpc
			return c.waitFleetReadyWithNodes(ctx, p, requireDPF, r)
		})
		result.DPFIngestionVerified = requireDPF && e == nil
		result.ReadyVerified = e == nil
	}
	return result, e
}
