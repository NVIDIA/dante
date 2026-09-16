// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"net/http"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

// MachineFlowSession adds simulator reconciliation state to a NICo API session.
type MachineFlowSession struct {
	*nico.MachineFlowSession
	req              nico.LifecycleRequest
	dryRun           bool
	datasetInstances *stratumSIMDatasetInstanceRecovery
}

// WrapMachineFlow leaves authentication and request transport owned by NICo.
func WrapMachineFlow(session *nico.MachineFlowSession) *MachineFlowSession {
	return &MachineFlowSession{MachineFlowSession: session, req: session.RequestMetadata(), dryRun: session.IsDryRun()}
}

// LifecycleHTTPClient opens sessions with plugin-owned reconciliation state.
type LifecycleHTTPClient struct{ *nico.LifecycleHTTPClient }

func NewLifecycleHTTPClient(client *http.Client, insecure bool) *LifecycleHTTPClient {
	return &LifecycleHTTPClient{nico.NewLifecycleHTTPClient(client, insecure)}
}
func NewLifecycleHTTPClientWithTimeout(client *http.Client, insecure bool, timeout time.Duration) *LifecycleHTTPClient {
	return &LifecycleHTTPClient{nico.NewLifecycleHTTPClientWithTimeout(client, insecure, timeout)}
}
func (c *LifecycleHTTPClient) OpenMachineFlow(ctx context.Context, req nico.MachineFlowRequest) (*MachineFlowSession, []nico.LifecycleOperationResult, error) {
	session, ops, err := c.LifecycleHTTPClient.OpenMachineFlow(ctx, req)
	if err != nil {
		return nil, ops, err
	}
	return WrapMachineFlow(session), ops, nil
}
func (s *MachineFlowSession) doJSON(ctx context.Context, name, method, path, evidence string, payload any, statuses []int, output any) (nico.LifecycleOperationResult, error) {
	return s.DoJSON(ctx, name, method, path, evidence, payload, statuses, output)
}
