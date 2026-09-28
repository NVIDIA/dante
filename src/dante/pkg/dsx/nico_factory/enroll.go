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
	for _, target := range []struct{ name, kind, cidr string }{{r.Name + "-bmc", "UNDERLAY", r.BMCNetwork}, {r.Name + "-host", "HOST_INBAND", r.HostNetwork}} {
		prefix, _ := netip.ParsePrefix(target.cidr)
		matches := 0
		for _, v := range segments {
			s := obj(v)
			cfg := obj(s["config"])
			name := str(obj(s["metadata"])["name"])
			overlap := false
			prefixes := array(cfg["prefixes"])
			for _, raw := range prefixes {
				q, e := netip.ParsePrefix(str(obj(raw)["prefix"]))
				if e != nil {
					return nil, nil, fmt.Errorf("invalid existing network segment prefix")
				}
				overlap = overlap || q.Overlaps(prefix)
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
			creates = append(creates, map[string]any{"name": target.name, "segmentType": target.kind, "mtu": 1500, "prefixes": []any{map[string]any{"prefix": target.cidr, "reserveFirst": 0}}})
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
		if d.HostIP != "" {
			wanted[d.HostIP] = d.HostMAC
			byMAC[d.HostMAC] = d.HostIP
		}
		if old := str(d.Current["bmcIpAddress"]); old != "" && old != d.IP {
			return nil, nil, fmt.Errorf("expected BMC already bound to a different address: %s", d.Label)
		}
		b, _ := json.Marshal(d.Current)
		desired := map[string]any{}
		_ = json.Unmarshal(b, &desired)
		desired["bmcIpAddress"] = d.IP
		desired["bmcRetainCredentials"] = true
		if d.HostIP != "" {
			nic := map[string]any{"macAddress": d.HostMAC, "fixedIp": d.HostIP, "primary": true, "networkSegmentType": "HOST_INBAND", "role": "EXPECTED_INTERFACE_ROLE_HOST", "ipAllocation": "EXPECTED_INTERFACE_IP_ALLOCATION_FIXED"}
			existing := array(d.Current["hostNics"])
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
			desired["hostNics"] = []any{nic}
			desired["dpuMode"] = "NO_DPU"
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
func (c Client) waitOwnership(ctx context.Context, p plan) error {
	previous := -1
	lastProgress := time.Now()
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
			if str(obj(i["machineId"])["id"]) != "" && i["associationType"] == "MACHINE" {
				owned++
			}
		}
		if owned != previous {
			previous = owned
			lastProgress = time.Now()
		} else if time.Since(lastProgress) > 5*time.Minute {
			return fmt.Errorf("BMC discovery made no source-ownership progress for five minutes; inspect Core exploration errors before retry")
		}
		log.Notice(fmt.Sprintf("Simulator discovery: %d/%d host sources owned; waiting for NICo BMC exploration", owned, total))
		if owned == total {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for predicted hosts: %w", ctx.Err())
		case <-time.After(10 * time.Second):
		}
	}
}
