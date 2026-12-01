// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_factory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestFreshRPCReadyRetriesSetupOnly(t *testing.T) {
	for _, code := range []codes.Code{codes.Unavailable, codes.DeadlineExceeded} {
		t.Run(code.String(), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			attempts, callbacks := 0, 0
			c := Client{WithFreshRPC: func(callCtx context.Context, run func(nico.SimulatorRPC) error) error {
				attempts++
				if callCtx != ctx {
					t.Fatal("setup window replaced or shortened callback session context")
				}
				if attempts == 1 {
					return status.Error(code, "Core is starting")
				}
				return run(fakeRPC(nil))
			}}
			err := c.WithRPCReady(ctx, func(rpc nico.SimulatorRPC) error {
				callbacks++
				if rpc == nil {
					t.Fatal("connected RPC was not forwarded")
				}
				return nil
			})
			if err != nil || attempts != 2 || callbacks != 1 {
				t.Fatalf("err=%v attempts=%d callbacks=%d", err, attempts, callbacks)
			}
		})
	}
}

func TestFreshRPCReadyDoesNotRetryStartedOperation(t *testing.T) {
	attempts, callbacks := 0, 0
	want := status.Error(codes.Unavailable, "operation may have reached Core")
	c := Client{WithFreshRPC: func(ctx context.Context, run func(nico.SimulatorRPC) error) error {
		attempts++
		return run(fakeRPC(nil))
	}}
	err := c.WithRPCReady(context.Background(), func(nico.SimulatorRPC) error {
		callbacks++
		return want
	})
	if err != want || attempts != 1 || callbacks != 1 {
		t.Fatalf("mutation could be replayed: err=%v attempts=%d callbacks=%d", err, attempts, callbacks)
	}
}

func TestFreshRPCReadyDoesNotRetryPermanentSetupFailure(t *testing.T) {
	attempts := 0
	want := status.Error(codes.PermissionDenied, "identity rejected")
	c := Client{WithFreshRPC: func(context.Context, func(nico.SimulatorRPC) error) error {
		attempts++
		return want
	}}
	err := c.WithRPCReady(context.Background(), func(nico.SimulatorRPC) error {
		t.Fatal("operation ran despite setup denial")
		return nil
	})
	if err != want || attempts != 1 {
		t.Fatalf("permanent failure retried: err=%v attempts=%d", err, attempts)
	}
}

func TestFreshRPCReadyCancellation(t *testing.T) {
	for _, duringSetup := range []bool{false, true} {
		t.Run(map[bool]string{false: "already-canceled", true: "setup-canceled"}[duringSetup], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if !duringSetup {
				cancel()
			}
			attempts := 0
			c := Client{WithFreshRPC: func(context.Context, func(nico.SimulatorRPC) error) error {
				attempts++
				cancel()
				return status.Error(codes.Unavailable, "connection refused")
			}}
			err := c.WithRPCReady(ctx, func(nico.SimulatorRPC) error {
				t.Fatal("operation ran with canceled setup")
				return nil
			})
			wantAttempts := 0
			if duringSetup {
				wantAttempts = 1
			}
			if !errors.Is(err, context.Canceled) || attempts != wantAttempts {
				t.Fatalf("err=%v attempts=%d want=%d", err, attempts, wantAttempts)
			}
		})
	}
}

func TestFreshRPCReadyBackoffUsesCallerDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	attempts := 0
	c := Client{WithFreshRPC: func(context.Context, func(nico.SimulatorRPC) error) error {
		attempts++
		return status.Error(codes.Unavailable, "connection refused")
	}}
	err := c.WithRPCReady(ctx, func(nico.SimulatorRPC) error {
		t.Fatal("operation ran before setup succeeded")
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) || attempts != 1 {
		t.Fatalf("err=%v attempts=%d", err, attempts)
	}
}
