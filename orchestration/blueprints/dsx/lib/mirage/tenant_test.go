// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"encoding/json"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
)

func TestTenantEndpointUsesAllocatedServicePort(t *testing.T) {
	target := types.TenantEndpoint{Cluster: "training", Namespace: "dpf", Address: "192.0.2.10"}
	version := "provisioning.dpu.nvidia.com/v1alpha1"
	cluster := map[string]any{"apiVersion": version, "metadata": map[string]any{"uid": "cluster-uid"}, "spec": map[string]any{"type": "kamaji"}}
	svc := map[string]any{"spec": map[string]any{"type": "NodePort", "selector": map[string]any{"kamaji.clastix.io/name": target.Cluster},
		"ports": []any{map[string]any{"name": "kube-apiserver", "nodePort": float64(30804)}}}}
	owner := map[string]any{"apiVersion": version, "uid": "cluster-uid", "kind": "DPUCluster", "name": target.Cluster}
	profile := map[string]any{"port": float64(6443)}
	tenant := map[string]any{"metadata": map[string]any{"resourceVersion": "41", "ownerReferences": []any{owner}},
		"spec": map[string]any{"networkProfile": profile}}
	raw, err := tenantEndpointPatch(target, cluster, svc, tenant)
	var patch map[string]any
	if err != nil || json.Unmarshal(raw, &patch) != nil {
		t.Fatalf("endpoint patch: %v", err)
	}
	got := obj(obj(patch["spec"])["networkProfile"])
	if got["port"] != float64(30804) || got["address"] != target.Address || obj(patch["metadata"])["resourceVersion"] != "41" {
		t.Fatal(patch)
	}
	profile["port"], profile["address"] = got["port"], got["address"]
	if patch, err := tenantEndpointPatch(target, cluster, svc, tenant); err != nil || patch != nil {
		t.Fatal("retry changed an existing endpoint", err)
	}
	owner["uid"] = "another-cluster"
	if _, err := tenantEndpointPatch(target, cluster, svc, tenant); err == nil {
		t.Fatal("accepted a foreign tenant")
	}
}
