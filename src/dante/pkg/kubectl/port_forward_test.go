// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

type fakePortForwardProcess struct {
	wait func() error
}

func (p fakePortForwardProcess) Wait() error {
	return p.wait()
}

func TestSupervisePortForwardRestartsExitedProcessAndRetriesStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var starts atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		supervisePortForward(
			ctx,
			PortForwardRequest{Resource: "service/api", LocalPort: 18080, RemotePort: 8080},
			fakePortForwardProcess{wait: func() error { return errors.New("kubectl exited") }},
			func(startCtx context.Context) (portForwardProcess, error) {
				attempt := starts.Add(1)
				if attempt == 1 {
					return nil, errors.New("cluster temporarily unavailable")
				}
				return fakePortForwardProcess{wait: func() error {
					<-startCtx.Done()
					return startCtx.Err()
				}}, nil
			},
			portForwardSupervisorConfig{
				restartInitialDelay: time.Millisecond,
				restartMaxDelay:     2 * time.Millisecond,
				stableDuration:      time.Hour,
			},
		)
	}()

	deadline := time.Now().Add(time.Second)
	for starts.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	assert.Equal(t, starts.Load(), int32(2))

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("port-forward supervisor did not stop after context cancellation")
	}
}

func TestSupervisePortForwardDoesNotRestartAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var starts atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		supervisePortForward(
			ctx,
			PortForwardRequest{Resource: "service/api", LocalPort: 18080, RemotePort: 8080},
			fakePortForwardProcess{wait: func() error {
				<-ctx.Done()
				return ctx.Err()
			}},
			func(context.Context) (portForwardProcess, error) {
				starts.Add(1)
				return nil, errors.New("unexpected restart")
			},
			portForwardSupervisorConfig{restartInitialDelay: time.Millisecond},
		)
	}()

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("port-forward supervisor did not stop after context cancellation")
	}
	assert.Equal(t, starts.Load(), int32(0))
}

func TestPortForwardRestartDelayBacksOffAndCaps(t *testing.T) {
	conf := portForwardSupervisorConfig{
		restartInitialDelay: time.Second,
		restartMaxDelay:     5 * time.Second,
		stableDuration:      time.Minute,
	}

	assert.Equal(t, portForwardRestartDelay(0, conf), time.Second)
	assert.Equal(t, portForwardRestartDelay(2, conf), 2*time.Second)
	assert.Equal(t, portForwardRestartDelay(3, conf), 4*time.Second)
	assert.Equal(t, portForwardRestartDelay(4, conf), 5*time.Second)
	assert.Equal(t, portForwardRestartDelay(20, conf), 5*time.Second)
}

func TestWaitForPortStopsOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := waitForPort(ctx, 1, time.Minute)
	assert.Assert(t, errors.Is(err, context.Canceled))
}

func TestPortForwardDryRunRecordsWithoutStartingSupervisor(t *testing.T) {
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = "" })

	client, err := NewClient()
	assert.NilError(t, err)
	assert.NilError(t, client.PortForward(context.Background(), PortForwardRequest{
		Resource:   "service/api",
		Namespace:  "default",
		LocalPort:  18080,
		RemotePort: 8080,
	}))
}
