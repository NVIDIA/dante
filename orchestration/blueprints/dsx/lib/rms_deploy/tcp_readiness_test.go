// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package rms_deploy

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

type reconnectProbe struct {
	*fakeKube
	attempts int
}

func (k *reconnectProbe) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	k.attempts++
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > 5*time.Second {
		return nil, errors.New("unbounded connection attempt")
	}
	if k.attempts == 1 {
		return nil, context.DeadlineExceeded
	}
	return k.fakeKube.DialContext(ctx, network, address)
}
func TestTCPReadinessRetriesTransportWithinDeploymentDeadline(t *testing.T) {
	k := &reconnectProbe{fakeKube: newFake()}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := (Client{Kube: k}).waitForTCP(ctx, "10.152.183.20:8801"); err != nil || k.attempts != 2 {
		t.Fatalf("transport did not recover: %d %v", k.attempts, err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if err := (Client{Kube: k}).waitForTCP(ctx, "10.152.183.20:8801"); !errors.Is(err, context.Canceled) {
		t.Fatalf("ignored workflow cancellation: %v", err)
	}
}
