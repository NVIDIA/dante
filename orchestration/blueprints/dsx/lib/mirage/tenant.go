// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
)

// PrepareTenant binds a new guestless Kamaji API to the NodePort allocated by DPF.
func (c Client) PrepareTenant(ctx context.Context, target types.TenantEndpoint) error {
	ip, err := netip.ParseAddr(target.Address)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || !dnsLabel.MatchString(target.Cluster) ||
		!dnsLabel.MatchString(target.Namespace) || len(target.Cluster) > 63 || len(target.Namespace) > 63 {
		return fmt.Errorf("invalid Mirage tenant cluster, namespace or IPv4 endpoint")
	}
	if c.DryRun {
		return nil
	}
	for {
		objects := make([]map[string]any, 0, 3)
		for _, resource := range []string{"dpuclusters.provisioning.dpu.nvidia.com", "service", "tenantcontrolplanes.kamaji.clastix.io"} {
			object, err := c.Kube.Get(ctx, target.Namespace, resource, target.Cluster)
			if err != nil {
				return err
			}
			if object == nil {
				break
			}
			objects = append(objects, object)
		}
		if len(objects) == 3 {
			patch, err := tenantEndpointPatch(target, objects[0], objects[1], objects[2])
			if err != nil || patch == nil {
				return err
			}
			_, err = c.Kube.Kubectl(ctx, patch, "-n", target.Namespace, "patch", "tenantcontrolplanes.kamaji.clastix.io",
				target.Cluster, "--type=merge", "--patch-file=/dev/stdin")
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for DPF to create tenant %s/%s: %w", target.Namespace, target.Cluster, ctx.Err())
		case <-time.After(3 * time.Second):
		}
	}
}

func tenantEndpointPatch(target types.TenantEndpoint, cluster, service, tenant map[string]any) ([]byte, error) {
	spec := obj(cluster["spec"])
	clusterUID := str(obj(cluster["metadata"])["uid"])
	meta := obj(tenant["metadata"])
	owned := false
	for _, raw := range array(meta["ownerReferences"]) {
		ref := obj(raw)
		if ref["kind"] == "DPUCluster" && ref["apiVersion"] == cluster["apiVersion"] && ref["name"] == target.Cluster && ref["uid"] == clusterUID {
			owned = true
		}
	}
	svc := obj(service["spec"])
	if !owned || clusterUID == "" || spec["type"] != "kamaji" || spec["clusterEndpoint"] != nil ||
		svc["type"] != "NodePort" || obj(svc["selector"])["kamaji.clastix.io/name"] != target.Cluster {
		return nil, fmt.Errorf("tenant %s/%s does not match the guestless DPUCluster and its API Service", target.Namespace, target.Cluster)
	}
	var nodePort float64
	for _, raw := range array(svc["ports"]) {
		port := obj(raw)
		if port["name"] == "kube-apiserver" {
			nodePort, _ = port["nodePort"].(float64)
		}
	}
	if nodePort < 1 || nodePort > 65535 {
		return nil, fmt.Errorf("tenant API Service has no allocated kube-apiserver NodePort")
	}
	profile := obj(obj(tenant["spec"])["networkProfile"])
	if profile["address"] == target.Address && profile["port"] == nodePort {
		return nil, nil
	}
	if str(profile["address"]) != "" || profile["port"] != float64(6443) || len(obj(tenant["status"])) > 0 || str(meta["resourceVersion"]) == "" {
		return nil, fmt.Errorf("tenant %s/%s already has a different endpoint or provisioning status", target.Namespace, target.Cluster)
	}
	return json.Marshal(map[string]any{
		"metadata": map[string]any{"resourceVersion": meta["resourceVersion"]},
		"spec":     map[string]any{"networkProfile": map[string]any{"address": target.Address, "port": nodePort}},
	})
}
