// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package devlab

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
)

type dpfAccessWaits struct {
	Kubernetes
	resources []string
	missing   string
}

func (w *dpfAccessWaits) Kubectl(_ context.Context, _ []byte, args ...string) ([]byte, error) {
	resource := args[len(args)-1]
	w.resources = append(w.resources, resource)
	if resource == w.missing {
		return nil, errors.New("resource did not appear")
	}
	return nil, nil
}

func TestPrepareDPFAccessBeforeCore(t *testing.T) {
	access := types.DPFAccess{
		TenantEndpoint: types.TenantEndpoint{Cluster: "training", Namespace: "dpf", Address: "192.0.2.10"},
		ChartRegistry:  types.ChartRegistry{Namespace: "dpf", Registry: "chart.example:5000", Endpoint: "192.0.2.10:5000"},
		Fleet:          "workshop", NetworkImage: "registry.example/network:v1",
	}
	required := []string{"secret/training-admin-kubeconfig", "deployment/dpuservice-controller-manager", "issuer.cert-manager.io/dpf-provisioning-issuer"}
	for _, missing := range append(slices.Clone(required), "") {
		waits := &dpfAccessWaits{missing: missing}
		err := (Client{Kube: waits, DryRun: true}).PrepareDPFAccess(context.Background(), access, ChartClient{DryRun: true})
		expected := required
		if missing != "" {
			expected = required[:slices.Index(required, missing)+1]
		}
		if (err != nil) != (missing != "") || !slices.Equal(waits.resources, expected) {
			t.Fatalf("missing %q: waited for %v, error %v", missing, waits.resources, err)
		}
	}
}
