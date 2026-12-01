// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_factory

import (
	"context"
	"fmt"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// WithRPCReady retries transient setup failures only. Once the synchronous
// callback begins, its result is final because it may mutate Core. The two-minute
// window limits new attempts; in-flight setup keeps the caller's context because
// shortening that context would also shorten the successfully connected session.
func (c Client) WithRPCReady(ctx context.Context, operation func(nico.SimulatorRPC) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if operation == nil {
		return fmt.Errorf("fresh RPC readiness requires an operation")
	}
	if c.WithFreshRPC == nil {
		return operation(c.RPC)
	}
	retryUntil := time.Now().Add(2 * time.Minute)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		invoked := false
		err := c.WithFreshRPC(ctx, func(rpc nico.SimulatorRPC) error {
			invoked = true
			return operation(rpc)
		})
		if invoked || err == nil {
			return err
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if code := status.Code(err); code != codes.Unavailable && code != codes.DeadlineExceeded {
			return err
		}
		remaining := time.Until(retryUntil)
		if remaining <= 0 {
			return err
		}
		timer := time.NewTimer(min(2*time.Second, remaining))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		if !time.Now().Before(retryUntil) {
			return err
		}
	}
}
