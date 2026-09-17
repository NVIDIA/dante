// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmd

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/vm/internal/domain"
	"github.com/nvidia/dante/src/vm/internal/vmdconfig"
)

// fakePowerRunner records the daemon CLI invocations the executor issues and
// answers them from a script keyed by the subcommand.
type fakePowerRunner struct {
	calls   []string
	stopErr bool
	state   domain.MachineState
}

func (f *fakePowerRunner) run(_ context.Context, invocation CommandInvocation) (int, error) {
	command := invocation.Arguments[2]
	f.calls = append(f.calls, strings.Join(invocation.Arguments[2:], " "))
	switch command {
	case "stop":
		if f.stopErr {
			return 1, nil
		}
		f.state = domain.MachineStopped
		return 0, nil
	case "kill":
		f.state = domain.MachineStopped
		return 0, nil
	case "inspect":
		encoded, _ := json.Marshal(domain.Machine{ID: "m-1", Name: "host-2", State: f.state})
		_, _ = invocation.Stdout.Write(encoded)
		return 0, nil
	}
	return 0, errors.New("unexpected command " + command)
}

func TestGracefulShutdownEscalatesWhenGuestIgnoresIt(t *testing.T) {
	runner := &fakePowerRunner{stopErr: true, state: domain.MachineRunning}
	executor := &PowerCommandExecutor{RunCommand: runner.run}
	if err := executor.Apply(context.Background(), "/state", "m-1", "GracefulShutdown", vmdconfig.Default()); err != nil {
		t.Fatal(err)
	}
	want := []string{"stop m-1", "inspect m-1", "kill m-1"}
	if strings.Join(runner.calls, ",") != strings.Join(want, ",") {
		t.Errorf("calls = %v, want %v", runner.calls, want)
	}
}

func TestGracefulShutdownDoesNotEscalateWhenGuestStopped(t *testing.T) {
	// The stop command failed for another reason but the guest is down.
	runner := &fakePowerRunner{stopErr: true, state: domain.MachineStopped}
	executor := &PowerCommandExecutor{RunCommand: runner.run}
	if err := executor.Apply(context.Background(), "/state", "m-1", "GracefulShutdown", vmdconfig.Default()); err == nil {
		t.Fatal("stop failure on a stopped guest must surface")
	}
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "kill") {
			t.Errorf("kill issued although the guest was not running: %v", runner.calls)
		}
	}
	clean := &fakePowerRunner{state: domain.MachineRunning}
	if err := (&PowerCommandExecutor{RunCommand: clean.run}).Apply(context.Background(), "/state", "m-1", "GracefulShutdown", vmdconfig.Default()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(clean.calls, ",") != "stop m-1" {
		t.Errorf("clean shutdown calls = %v, want only stop", clean.calls)
	}
}
