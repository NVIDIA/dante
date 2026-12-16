// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
)

// waitFleetReady observes only the selected source-owned machines. Registration
// and a healthy sidecar do not stand in for NICo's terminal machine states.
func (c Client) waitFleetReady(ctx context.Context, p plan, requireDPF bool) error {
	return c.waitFleetReadyWithNodes(ctx, p, requireDPF, Request{})
}

func (c Client) waitFleetReadyWithNodes(ctx context.Context, p plan, requireDPF bool, r Request) error {
	verifiedDPUs := map[string]bool{}
	nativeDPUs := c.StartHostScouts != nil && r.RedfishProviders["dpu-bmc"] == "rust"
	firstObservation := map[string]time.Time{}
	for {
		reply, e := c.RPC(ctx, "FindInterfaces", map[string]any{})
		if e != nil {
			return e
		}
		byIP := map[string]map[string]any{}
		for _, raw := range array(reply["interfaces"]) {
			i := obj(raw)
			for _, address := range array(i["address"]) {
				byIP[str(address)] = i
			}
		}
		ids := []any{}
		wanted := map[string]bool{}
		hostIDs := map[string]bool{}
		dpuIDs := map[string]bool{}
		machines := map[string]string{}
		for _, d := range p.Devices {
			if d.HostIP == "" {
				continue
			}
			i := byIP[d.HostIP]
			if !strings.EqualFold(str(i["macAddress"]), d.HostMAC) {
				return fmt.Errorf("source interface ownership changed for %s", d.Label)
			}
			id := str(obj(i["machineId"])["id"])
			if id == "" || wanted[id] {
				return fmt.Errorf("missing or shared machine identity for %s", d.Label)
			}
			wanted[id] = true
			machines[d.HostIP] = id
			if isCompute(d.Kind) {
				hostIDs[id] = true
			} else if d.Kind == "bluefield-dpu" {
				dpuIDs[id] = true
			}
			ids = append(ids, map[string]any{"id": id})
		}
		if r.SimulatedNodeAccessSecret != "" && !nativeDPUs {
			if e := c.reconcileNodeBoots(ctx, r, p, machines, verifiedDPUs); e != nil {
				return e
			}
		}
		if requireDPF && len(hostIDs) == 0 {
			return fmt.Errorf("DPF ingestion requires an enrolled compute host")
		}
		ingested := 0
		ready := 0
		seen := map[string]bool{}
		for offset := 0; offset < len(ids); offset += 128 {
			v, e := c.RPC(ctx, "FindMachinesByIds", map[string]any{"machine_ids": ids[offset:min(offset+128, len(ids))]})
			if e != nil {
				return e
			}
			for _, raw := range array(v["machines"]) {
				m := obj(raw)
				id := str(obj(m["id"])["id"])
				if !wanted[id] || seen[id] {
					return fmt.Errorf("unexpected machine in readiness observation")
				}
				seen[id] = true
				if requireDPF && hostIDs[id] {
					dpf := obj(obj(m["config"])["dpf"])
					if dpf["enabled"] == true && dpf["usedForIngestion"] == true {
						ingested++
					}
				}
				if nativeDPUs && dpuIDs[id] {
					// A retained Core machine can stay Ready across a rootfs replacement.
					// Wait for the stock agent to publish a new observation to NICo.
					status := obj(m["status"])
					observed, err := time.Parse(time.RFC3339Nano, str(status["lastObservationTime"]))
					baseline, seen := firstObservation[id]
					if !seen {
						firstObservation[id] = observed
					}
					if !seen || err != nil || !observed.After(baseline) || str(status["dpuAgentVersion"]) == "" {
						continue
					}
				}
				if m["state"] == "Ready" {
					ready++
				}
			}
		}
		log.Notice(fmt.Sprintf("Simulator NICo machine readiness: %d/%d Ready", ready, len(ids)))
		if requireDPF {
			log.Notice(fmt.Sprintf("Simulator NICo DPF ingestion: %d/%d hosts", ingested, len(hostIDs)))
		}
		if ready == len(ids) && len(seen) == len(ids) && (!requireDPF || ingested == len(hostIDs)) {
			for _, d := range p.Devices {
				if !directBMC(r, d) {
					continue
				}
				report, err := c.RPC(ctx, "Explore", map[string]any{"ipAddress": d.IP})
				if err != nil {
					return fmt.Errorf("direct BMC exploration for %s: %w", d.Label, err)
				}
				if !matchesBMCReport(report, d) {
					return fmt.Errorf("NICo did not read the expected serial from %s", d.Label)
				}
			}
			if c.AlignDPUCredential != nil {
				return c.checkDPUExploration(ctx, p, byIP, nil)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("fleet readiness deadline: %d/%d Ready, DPF ingestion required=%t observed=%d/%d: %w", ready, len(ids), requireDPF, ingested, len(hostIDs), ctx.Err())
		case <-time.After(10 * time.Second):
		}
	}
}

// DPF can rotate the BMC password while Site Explorer is logging in. Core can
// mark the DPU Ready while a retained exploration error prevents allocations.
func (c Client) checkDPUExploration(ctx context.Context, p plan, interfaces map[string]map[string]any, bootstrapRepairs map[string]bool) error {
	snapshot, err := c.RPC(ctx, "GetSiteExplorationReport", map[string]any{})
	if err != nil {
		return err
	}
	endpoints := make(map[string]map[string]any)
	for _, raw := range array(snapshot["endpoints"]) {
		ep := obj(raw)
		endpoints[str(ep["address"])] = ep
	}
	for _, d := range p.Devices {
		if d.Parent == "" || d.HostIP == "" {
			continue
		}
		ep := endpoints[d.IP]
		report := obj(ep["report"])
		last := str(report["lastExplorationError"])
		if bootstrapRepairs != nil && explorationErrorType(last) != "AvoidLockout" {
			// Endpoints may still be missing or in retryable preingestion states.
			continue
		}
		if len(report) == 0 {
			return fmt.Errorf("missing Site Explorer report for DPU %s", d.Label)
		}
		if last == "" {
			continue
		}
		failure := explorationErrorType(last)
		if failure != "AvoidLockout" && failure != "IntermittentUnauthorized" {
			return fmt.Errorf("DPU %s has an unresolved Site Explorer error", d.Label)
		}
		if d.MAC == "" || !strings.EqualFold(str(interfaces[d.IP]["macAddress"]), d.MAC) {
			return fmt.Errorf("cannot verify BMC interface ownership for DPU %s", d.Label)
		}
		if bootstrapRepairs != nil {
			if bootstrapRepairs[d.IP] {
				return fmt.Errorf("DPU %s returned to Site Explorer lockout after recovery", d.Label)
			}
			address := p.bmcAddress(d.Label)
			if err := c.AlignDPUCredential(ctx, d.MAC, address, d.Port); err != nil {
				return err
			}
		} else if !strings.EqualFold(str(ep["preingestionState"]), "Complete") {
			return fmt.Errorf("BMC ingestion incomplete for DPU %s", d.Label)
		}
		address := map[string]any{"ipAddress": d.IP}
		if failure == "AvoidLockout" {
			// Ad-hoc Explore authenticates with Core's current credential without
			// replacing the stored report. Match the live serial before clearing.
			probe, err := c.RPC(ctx, "Explore", address)
			if err != nil {
				return fmt.Errorf("verify DPU %s BMC before clearing lockout: %w", d.Label, err)
			}
			if !matchesBMCReport(probe, d) {
				return fmt.Errorf("BMC inventory did not verify DPU %s before clearing lockout", d.Label)
			}
			if _, err := c.RPC(ctx, "ClearSiteExplorationError", address); err != nil {
				return err
			}
		}
		refreshed, err := c.RPC(ctx, "RefreshEndpointReport", address)
		if err != nil {
			return err
		}
		if refreshed["address"] != d.IP || refreshed["explorationRequested"] == true || !matchesBMCReport(obj(refreshed["report"]), d) {
			return fmt.Errorf("could not confirm refreshed Site Explorer report for DPU %s", d.Label)
		}
		if bootstrapRepairs != nil {
			bootstrapRepairs[d.IP] = true
		}
	}
	return nil
}

func explorationErrorType(last string) string {
	var failure struct{ Type string }
	if json.Unmarshal([]byte(last), &failure) != nil {
		return ""
	}
	return failure.Type
}

func matchesBMCReport(report map[string]any, d device) bool {
	if d.Serial == "" || report["endpointType"] != "Bmc" || str(report["lastExplorationError"]) != "" {
		return false
	}
	collection := "systems"
	if d.Kind == "gb200-nvl-switch-tray" {
		// Switch tray identity is published in Chassis, while Systems describes its controller.
		collection = "chassis"
	}
	for _, resource := range array(report[collection]) {
		if obj(resource)["serialNumber"] == d.Serial {
			return true
		}
	}
	return false
}
