// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"golang.org/x/sync/errgroup"
	"net/netip"
	"reflect"
	"strings"
	"time"
)

func (c Client) enrollmentPlan(ctx context.Context, r Request, p plan) ([]map[string]any, []device, error) {
	r = sourceNetworkDefaults(r)
	got, e := c.RPC(ctx, "FindNetworkSegmentIds", map[string]any{})
	if e != nil {
		return nil, nil, e
	}
	segments := []any{}
	if ids := array(got["networkSegmentsIds"]); len(ids) > 0 {
		got, e = c.RPC(ctx, "FindNetworkSegmentsByIds", map[string]any{"networkSegmentsIds": ids})
		if e != nil {
			return nil, nil, e
		}
		segments = array(got["networkSegments"])
	}
	creates := []map[string]any{}
	for _, target := range []struct{ name, kind, cidr string }{{r.Name + "-bmc", "UNDERLAY", r.BMCNetwork}, {r.Name + "-host", "HOST_INBAND", r.HostNetwork}, {r.Name + "-dpu", "UNDERLAY", r.DPUOSNetwork}, {"admin", "ADMIN", r.AdminNetwork}} {
		prefix, _ := netip.ParsePrefix(target.cidr)
		matches := 0
		for _, v := range segments {
			s := obj(v)
			cfg := obj(s["config"])
			name := str(obj(s["metadata"])["name"])
			overlap := false
			sharedAdmin := r.SharedSiteAgentNamespace != "" && target.kind == "ADMIN"
			containsPool := false
			prefixes := array(cfg["prefixes"])
			for _, raw := range prefixes {
				q, e := netip.ParsePrefix(str(obj(raw)["prefix"]))
				if e != nil {
					return nil, nil, fmt.Errorf("invalid existing network segment prefix")
				}
				overlap = overlap || q.Overlaps(prefix)
				containsPool = containsPool || (q.Bits() <= prefix.Bits() && q.Contains(prefix.Addr()))
			}
			if sharedAdmin && cfg["segmentType"] == "ADMIN" && containsPool && s["deleted"] == nil {
				matches++
				continue
			}
			if name == target.name || overlap {
				if name != target.name || cfg["segmentType"] != target.kind || len(prefixes) != 1 || obj(prefixes[0])["prefix"] != target.cidr || s["deleted"] != nil {
					return nil, nil, fmt.Errorf("network segment conflicts with %s", target.name)
				}
				matches++
			}
		}
		if matches > 1 {
			return nil, nil, fmt.Errorf("duplicate network segments")
		}
		if matches == 0 {
			if r.SharedSiteAgentNamespace != "" && target.kind == "ADMIN" {
				return nil, nil, fmt.Errorf("shared workshop admin pool %s must belong to an existing ADMIN segment", target.cidr)
			}
			entry := map[string]any{"prefix": target.cidr, "reserveFirst": 0}
			if target.kind == "ADMIN" {
				entry["gateway"] = prefix.Addr().Next().String()
				entry["reserveFirst"] = 2
			}
			creates = append(creates, map[string]any{"name": target.name, "segmentType": target.kind, "mtu": 1500, "prefixes": []any{entry}})
		}
	}
	got, e = c.RPC(ctx, "FindInterfaces", map[string]any{})
	if e != nil {
		return nil, nil, e
	}
	wanted := map[string]string{}
	byMAC := map[string]string{}
	updates := []device{}
	for _, d := range p.Devices {
		wanted[d.IP] = d.MAC
		byMAC[d.MAC] = d.IP
		if d.NVOSIP != "" {
			wanted[d.NVOSIP] = d.NVOSMAC
			byMAC[d.NVOSMAC] = d.NVOSIP
		}
		if d.HostIP != "" {
			wanted[d.HostIP] = d.HostMAC
			byMAC[d.HostMAC] = d.HostIP
		}
		if d.Update == "" {
			continue // Attached DPU interfaces are declared on their expected host.
		}
		if old := str(d.Current["bmcIpAddress"]); old != "" && old != d.IP {
			return nil, nil, fmt.Errorf("expected BMC already bound to a different address: %s", d.Label)
		}
		b, _ := json.Marshal(d.Current)
		desired := map[string]any{}
		_ = json.Unmarshal(b, &desired)
		desired["bmcIpAddress"] = d.IP
		desired["bmcRetainCredentials"] = true
		if d.NVOSIP != "" {
			if old := str(d.Current["nvosIpAddress"]); old != "" && old != d.NVOSIP {
				return nil, nil, fmt.Errorf("expected NVOS already bound to a different address: %s", d.Label)
			}
			desired["nvosIpAddress"] = d.NVOSIP
		}
		if d.HostIP != "" {
			nic := map[string]any{"macAddress": d.HostMAC, "fixedIp": d.HostIP, "primary": true, "networkSegmentType": sourceSegment(d, p.Devices), "role": "EXPECTED_INTERFACE_ROLE_HOST", "ipAllocation": "EXPECTED_INTERFACE_IP_ALLOCATION_FIXED"}
			existing := array(d.Current["hostNics"])
			hasDPU := false
			for _, candidate := range p.Devices {
				hasDPU = hasDPU || candidate.Parent == d.Label
			}
			dpuNICs := []any{}
			if hasDPU {
				hostNICs := []any{}
				for _, raw := range existing {
					role := str(obj(raw)["role"])
					if role == "EXPECTED_INTERFACE_ROLE_DPU_OS" || role == "EXPECTED_INTERFACE_ROLE_DPU_BMC" {
						dpuNICs = append(dpuNICs, raw)
					} else {
						hostNICs = append(hostNICs, raw)
					}
				}
				existing = hostNICs
			}
			if len(existing) > 0 {
				if len(existing) != 1 {
					return nil, nil, fmt.Errorf("host has multiple declared NICs: %s", d.Label)
				}
				old := obj(existing[0])
				for key, v := range nic {
					seen := old[key]
					if key == "macAddress" {
						seen = strings.ToLower(str(seen))
					}
					if key == "role" && seen == nil {
						seen = "EXPECTED_INTERFACE_ROLE_HOST"
					}
					if !reflect.DeepEqual(seen, v) {
						return nil, nil, fmt.Errorf("host interface conflicts with prepared identity: %s", d.Label)
					}
				}
				nic = old
			}
			desired["hostNics"] = append(dpuNICs, nic)
			if hasDPU {
				declared, err := preparedDPUNICs(d, p.Devices, dpuNICs)
				if err != nil {
					return nil, nil, err
				}
				desired["hostNics"] = append(declared, nic)
				desired["dpuMode"] = "DPU_MODE"
			} else {
				desired["dpuMode"] = "NO_DPU"
			}
		}
		if !reflect.DeepEqual(desired, d.Current) {
			d.Current = desired
			updates = append(updates, d)
		}
	}
	for _, v := range array(got["interfaces"]) {
		i := obj(v)
		mac := strings.ToLower(str(i["macAddress"]))
		for _, raw := range array(i["address"]) {
			ip := str(raw)
			if want, ok := wanted[ip]; ok && mac != want {
				return nil, nil, fmt.Errorf("address already belongs to another interface")
			}
			if want, ok := byMAC[mac]; ok && ip != want {
				return nil, nil, fmt.Errorf("MAC already owns another source address")
			}
		}
	}
	return creates, updates, nil
}
func (c Client) enroll(ctx context.Context, creates []map[string]any, updates []device) error {
	for _, v := range creates {
		if _, e := c.RPC(ctx, "CreateNetworkSegment", v); e != nil {
			return e
		}
	}
	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(8)
	for _, d := range updates {
		d := d
		group.Go(func() error { _, e := c.RPC(gctx, d.Update, d.Current); return e })
	}
	if e := group.Wait(); e != nil {
		return fmt.Errorf("enrollment stopped after an uncertain update; rerun readback checks before retry: %w", e)
	}
	log.Notice(fmt.Sprintf("Simulator expected inventory bound: %d updates", len(updates)))
	return nil
}

// waitBootstrapOwnership waits for BMC-created machines and correctly reserved
// source addresses. DPU DiscoverMachine associates the OS source itself, so
// requiring that association before starting its agent would deadlock enrollment.
func (c Client) waitBootstrapOwnership(ctx context.Context, p plan) error {
	return c.waitSourceOwnership(ctx, p, true)
}

func (c Client) waitOwnership(ctx context.Context, p plan) error {
	return c.waitSourceOwnership(ctx, p, false)
}

func (c Client) waitSourceOwnership(ctx context.Context, p plan, bootstrap bool) error {
	bootstrapRepairs := map[string]bool{}
	var nextExplorationCheck time.Time
	for {
		got, e := c.RPC(ctx, "FindInterfaces", map[string]any{})
		if e != nil {
			return e
		}
		interfaces := map[string]map[string]any{}
		for _, v := range array(got["interfaces"]) {
			i := obj(v)
			for _, ip := range array(i["address"]) {
				interfaces[str(ip)] = i
			}
		}
		total, owned := 0, 0
		for _, d := range p.Devices {
			if d.HostIP == "" {
				continue
			}
			total++
			i := interfaces[d.HostIP]
			if strings.ToLower(str(i["macAddress"])) != d.HostMAC {
				continue
			}
			machineID := str(obj(i["machineId"])["id"])
			if d.Parent != "" {
				bmc := interfaces[d.IP]
				bmcID := str(obj(bmc["machineId"])["id"])
				if strings.ToLower(str(bmc["macAddress"])) != d.MAC || bmcID == "" || bmc["associationType"] != "MACHINE" {
					continue
				}
				if machineID != "" && machineID != bmcID {
					return fmt.Errorf("DPU %s source belongs to a different machine than its BMC", d.Label)
				}
				if bootstrap && machineID == "" && (i["associationType"] == "NONE" || i["associationType"] == nil) {
					owned++
					continue
				}
			}
			if machineID != "" && i["associationType"] == "MACHINE" {
				owned++
			}
		}
		phase := "source ownership"
		if bootstrap {
			phase = "BMC discovery and source reservations"
		}
		log.Notice(fmt.Sprintf("Simulator discovery: %d/%d verified for %s", owned, total, phase))
		if owned == total {
			return nil
		}
		if bootstrap && c.AlignDPUCredential != nil && time.Now().After(nextExplorationCheck) {
			if err := c.checkDPUExploration(ctx, p, interfaces, bootstrapRepairs); err != nil {
				return err
			}
			nextExplorationCheck = time.Now().Add(30 * time.Second)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for predicted hosts: %w", ctx.Err())
		case <-time.After(10 * time.Second):
		}
	}
}
