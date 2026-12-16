// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package devlab

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
)

// PrepareDPFAccess waits for the upstream controllers to create their resources
// before NICo installs service templates and service interfaces that consume them.
func (c Client) PrepareDPFAccess(ctx context.Context, access types.DPFAccess, charts ChartClient) error {
	tenant := access.TenantEndpoint
	if tenant != (types.TenantEndpoint{}) {
		if err := c.PrepareTenant(ctx, tenant); err != nil {
			return err
		}
		secret := "secret/" + tenant.Cluster + "-admin-kubeconfig"
		if _, err := c.Kube.Kubectl(ctx, nil, "-n", tenant.Namespace, "wait", "--for=create", "--timeout=5m", secret); err != nil {
			return fmt.Errorf("wait for DevLab tenant %s/%s: %w", tenant.Namespace, secret, err)
		}
	}
	registry := access.ChartRegistry
	if registry != (types.ChartRegistry{}) {
		for _, resource := range []string{"deployment/dpuservice-controller-manager", "issuer.cert-manager.io/dpf-provisioning-issuer"} {
			if _, err := c.Kube.Kubectl(ctx, nil, "-n", registry.Namespace, "wait", "--for=create", "--timeout=3m", resource); err != nil {
				return fmt.Errorf("wait for DevLab chart reader dependency %s/%s: %w", registry.Namespace, resource, err)
			}
		}
		return charts.Configure(ctx, access.Fleet, access.NetworkImage, registry)
	}
	return nil
}
