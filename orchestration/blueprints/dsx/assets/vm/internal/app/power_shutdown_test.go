// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package app

import (
	"context"
	"errors"
	"github.com/nvidia/dante/src/vm/internal/domain"
	"testing"
)

func TestGracefulBMCShutdownFallback(t *testing.T) {
	for _, tc := range []struct {
		name                                             string
		state                                            domain.MachineState
		canceled, stopOK, killFails, wantKill, wantError bool
	}{
		{name: "firmware ignores shutdown", state: domain.MachineRunning, wantKill: true},
		{name: "normal shutdown", stopOK: true},
		{name: "already stopped", state: domain.MachineStopped, wantError: true},
		{name: "canceled", state: domain.MachineRunning, canceled: true, wantError: true},
		{name: "force stop fails", state: domain.MachineRunning, killFails: true, wantKill: true, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.canceled {
				cancel()
			}
			killed := false
			failure := errors.New("stop failed")
			machines := MachineService{
				Stop: func(context.Context, MachineTargetRequest) (MachineResponse, error) {
					if tc.stopOK {
						return MachineResponse{}, nil
					}
					return MachineResponse{}, failure
				},
				InspectExact: func(context.Context, MachineTargetRequest) (MachineResponse, error) {
					return MachineResponse{Machine: domain.Machine{State: tc.state}}, nil
				},
				Kill: func(context.Context, MachineTargetRequest) (MachineResponse, error) {
					killed = true
					if tc.killFails {
						return MachineResponse{}, errors.New("kill failed")
					}
					return MachineResponse{}, nil
				},
			}
			_, err := gracefulBMCShutdown(ctx, machines, "target")
			if killed != tc.wantKill || (err != nil) != tc.wantError {
				t.Fatalf("killed=%v error=%v", killed, err)
			}
			if tc.wantError && !errors.Is(err, failure) {
				t.Fatalf("lost shutdown cause: %v", err)
			}
		})
	}
}
