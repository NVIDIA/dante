// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package qemu

import (
	"context"
	"errors"
	"testing"

	vmbackend "github.com/nvidia/dante/src/vm/internal/backend"
	toolqemu "github.com/nvidia/dante/src/vm/internal/clients/qemu"
	qemudry "github.com/nvidia/dante/src/vm/internal/clients/qemu/dryrun"
	"github.com/nvidia/dante/src/vm/internal/domain"
)

type pausedStartClient struct {
	*qemudry.Client
	cause error
}

func (c *pausedStartClient) Start(ctx context.Context, request toolqemu.StartRequest) (toolqemu.Runtime, error) {
	runtime, err := c.Client.Start(ctx, request)
	if err != nil {
		return runtime, err
	}
	if err := c.Client.Pause(ctx, toolqemu.Target{ID: request.ID, Name: request.Name, Runtime: runtime}); err != nil {
		return runtime, err
	}
	return runtime, c.cause
}

// Live.Observe reports process liveness; RuntimeState separately checks whether
// the guest CPUs are executing. A paused process must not pass the start gate.
func (c *pausedStartClient) Observe(ctx context.Context, target toolqemu.Target) (toolqemu.Observation, error) {
	observation, err := c.Client.Observe(ctx, target)
	if err != nil {
		return observation, err
	}
	if observation.State == toolqemu.RuntimePaused {
		observation.State = toolqemu.RuntimeRunning
	}
	return observation, nil
}

func TestStartFailureDoesNotPromotePausedRuntime(t *testing.T) {
	cause := errors.New("native device startup gate failed")
	client := &pausedStartClient{Client: qemudry.New(t.TempDir()), cause: cause}
	b := NewWithClient(client)
	_, err := b.Start(t.Context(), domain.Machine{ID: "id", Name: "node", Arch: "aarch64", CPUs: 1, MemoryMiB: 512}, domain.NetworkAttachment{}, vmbackend.StartOptions{})
	if !errors.Is(err, cause) {
		t.Fatalf("Start() error = %v, want original startup gate error", err)
	}
}
