// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

func (c Client) ReconcileBMCRootCredentials(ctx context.Context, certificate *ClientCertificate, req nico.ForgeAdminRequest) error {
	return c.Client.ReconcileBMCRootCredentials(ctx, certificate.base(), req)
}
func (c Client) SetSiteExplorerMachineCreation(ctx context.Context, certificate *ClientCertificate, enabled bool) error {
	return c.Client.SetSiteExplorerMachineCreation(ctx, certificate.base(), enabled)
}
func (c Client) SetSiteExplorerBMCProxy(ctx context.Context, certificate *ClientCertificate, target string) error {
	return c.Client.SetSiteExplorerBMCProxy(ctx, certificate.base(), target)
}
func (c Client) ClearSiteExplorerError(ctx context.Context, certificate *ClientCertificate, ipAddress string) error {
	return c.Client.ClearSiteExplorerError(ctx, certificate.base(), ipAddress)
}
func (c Client) EnableSiteExplorerEndpointLockdown(ctx context.Context, certificate *ClientCertificate, ipAddress string) error {
	return c.Client.EnableSiteExplorerEndpointLockdown(ctx, certificate.base(), ipAddress)
}
func (c Client) ForceDeleteForgeMachine(ctx context.Context, certificate *ClientCertificate, machineID string) error {
	return c.Client.ForceDeleteForgeMachine(ctx, certificate.base(), machineID)
}
func (c Client) GetForgeMachineState(ctx context.Context, certificate *ClientCertificate, machineID string) (string, bool, error) {
	return c.Client.GetForgeMachineState(ctx, certificate.base(), machineID)
}
func (c Client) GetExpectedMachineLinks(ctx context.Context, certificate *ClientCertificate, req nico.ExpectedMachineLinksRequest) ([]nico.LinkedExpectedMachine, error) {
	return c.Client.GetExpectedMachineLinks(ctx, certificate.base(), req)
}
