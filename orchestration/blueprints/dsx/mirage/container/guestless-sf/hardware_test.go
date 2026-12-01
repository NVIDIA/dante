// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"context"
	"testing"

	"github.com/containerd/nri/pkg/api"
)

func TestRackDiscoveryLeavesOtherContainersAlone(t *testing.T) {
	labels := map[string]string{
		"app.kubernetes.io/name":                   "nico-dpu-agent",
		"svc.dpu.nvidia.com/dpudeployment-service": "carbide-dpu-agent",
	}
	for _, tc := range []struct {
		namespace, name string
		labels          map[string]string
	}{
		{"dpf-operator-system", "nico-dpu-agent", labels},
		{"dpf-operator-system", "nico-lldp-sidecar", labels},
		{"another-tenant", "nico-dpu-agent-init", labels},
		{"dpf-operator-system", "nico-dpu-agent-init", nil},
		{"dpf-operator-system", "sfc-controller", map[string]string{"app": "sfc-controller-node", "dpu.nvidia.com/component": "sfc-controller"}},
		{"dpf-operator-system", "hbn-init", map[string]string{"svc.dpu.nvidia.com/dpudeployment-service": "doca-hbn"}},
		{"kube-system", "kube-proxy", map[string]string{"k8s-app": "kube-proxy"}},
	} {
		pod := &api.PodSandbox{Namespace: tc.namespace, Labels: tc.labels}
		got, updates, err := (rackDiscovery{}).CreateContainer(context.Background(), pod, &api.Container{Name: tc.name})
		if got != nil || updates != nil || err != nil {
			t.Errorf("unexpected adjustment for %s/%s: %v %v %v", tc.namespace, tc.name, got, updates, err)
		}
	}
}
