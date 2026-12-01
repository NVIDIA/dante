// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
)

const sharedProxyLabel = "dante.nvidia.com/stratumsim-proxy"

func (c Client) checkSharedProxyAddresses(ctx context.Context, r Request, p plan) error {
	services, err := sharedProxyServices(r, p)
	if err != nil || len(services) == 0 {
		return err
	}
	desired := map[string]string{}
	for _, svc := range services {
		external := obj(svc["spec"])["externalIPs"].([]string)[0]
		desired[external] = str(obj(svc["metadata"])["name"])
	}
	for _, kind := range []string{"nodes", "services"} {
		raw, err := c.Kube.Kubectl(ctx, nil, "get", kind, "--all-namespaces", "-o", "json")
		if err != nil {
			return err
		}
		var inventory struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(raw, &inventory); err != nil {
			return fmt.Errorf("read shared proxy address inventory: %w", err)
		}
		for _, item := range inventory.Items {
			spec, status, metadata := obj(item["spec"]), obj(item["status"]), obj(item["metadata"])
			var reserved []any
			reserved = append(reserved, spec["clusterIP"], spec["loadBalancerIP"])
			for _, entry := range array(obj(status["loadBalancer"])["ingress"]) {
				reserved = append(reserved, obj(entry)["ip"])
			}
			for _, entry := range array(status["addresses"]) {
				reserved = append(reserved, obj(entry)["address"])
			}
			for _, ip := range reserved {
				if desired[str(ip)] != "" {
					return fmt.Errorf("workshop address %s already belongs to %s/%s", ip, kind, metadata["name"])
				}
			}
			for _, ip := range array(spec["externalIPs"]) {
				if name := desired[str(ip)]; name != "" {
					if metadata["name"] != name || metadata["namespace"] != r.Namespace || obj(metadata["labels"])[ownerKey] != r.Name ||
						obj(metadata["annotations"])[fingerprintKey] != p.Fingerprint {
						return fmt.Errorf("workshop address %s is already published by %s/%s", ip, metadata["namespace"], metadata["name"])
					}
				}
			}
		}
	}
	return nil
}

// The BMC address is part of NICo's equipment identity. Each Service retains
// that address while selecting a distinct port of the same fleet proxy.
func sharedProxyServices(r Request, p plan) ([]map[string]any, error) {
	if r.SharedSiteAgentNamespace == "" {
		return nil, nil
	}
	var services []map[string]any
	used := map[int]bool{}
	port := func(name string, public, mapped int) map[string]any {
		return map[string]any{"name": name, "port": public, "targetPort": mapped, "protocol": "TCP"}
	}
	add := func(address string, ports ...map[string]any) error {
		ip, err := netip.ParseAddr(address)
		if err != nil || !ip.Is4() || !(ip.IsPrivate() || netip.MustParsePrefix("198.18.0.0/15").Contains(ip)) {
			return fmt.Errorf("workshop Service address %q must be a private or benchmarking IPv4 address", address)
		}
		for _, endpoint := range ports {
			n := endpoint["targetPort"].(int)
			if n < 1024 || n > 65535 || used[n] {
				return fmt.Errorf("workshop proxy requires distinct unprivileged device ports: %d", n)
			}
			used[n] = true
		}
		name := r.Name + "-" + strings.ReplaceAll(address, ".", "-")
		metadata := meta(r, name, r.Namespace)
		metadata["annotations"] = map[string]any{"dante.nvidia.com/site-id": r.SiteID, fingerprintKey: p.Fingerprint}
		services = append(services, map[string]any{"apiVersion": "v1", "kind": "Service", "metadata": metadata,
			"spec": map[string]any{"type": "ClusterIP", "externalIPs": []string{address}, "ports": ports,
				"selector": map[string]any{ownerKey: r.Name, sharedProxyLabel: r.Name}}})
		return nil
	}
	for _, d := range p.Devices {
		if err := add(d.IP, port("redfish", 443, d.Port)); err != nil {
			return nil, err
		}
		if d.NVOSIP != "" {
			if err := add(d.NVOSIP, port("nvue", 443, d.NVUEPort), port("ssh", 22, d.SSHPort), port("nmxc", 9370, d.NMXCPort)); err != nil {
				return nil, err
			}
		}
	}
	return services, nil
}
