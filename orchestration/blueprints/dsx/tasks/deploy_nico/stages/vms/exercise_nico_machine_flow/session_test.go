// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
)

func TestSessionInitializationWaitsForRestartedEndpoint(t *testing.T) {
	for _, status := range []int{0, 429, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			api := &fakeMachineFlowAPI{}
			result := &types.Result{}
			calls := 0
			open := func(context.Context) (machineFlowSession, []nico.LifecycleOperationResult, error) {
				calls++
				operation := passedOperation("initialize-machine-flow-service-account")
				if calls < 3 {
					operation.Passed = false
					return nil, []nico.LifecycleOperationResult{operation}, fmt.Errorf("initialize: %w", &nico.MachineFlowAPIError{StatusCode: status, Retryable: true})
				}
				return api, []nico.LifecycleOperationResult{operation}, nil
			}
			session, err := (stage{}).pollMachineFlowSession(context.Background(), 0, result, open)
			if err != nil || session != api || calls != 3 {
				t.Fatalf("session=%v attempts=%d error=%v", session, calls, err)
			}
			if len(result.Transitions) != 2 || result.Transitions[0].State != "WaitingForEndpoint" || result.Transitions[1].State != "Initialized" {
				t.Fatalf("missing recovery evidence: %+v", result.Transitions)
			}
			if api.ensureCalls != 0 || api.powerCalls != 0 || api.validationCalls != 0 {
				t.Fatal("initialization submitted machine mutations")
			}
		})
	}
}

func TestSessionInitializationDoesNotRetryTerminalFailures(t *testing.T) {
	for _, failure := range []error{
		errors.New("authentication failed"),
		errors.New("missing OpenAPI route"),
		&nico.MachineFlowAPIError{StatusCode: 401},
		&nico.MachineFlowAPIError{StatusCode: 403},
	} {
		calls := 0
		result := &types.Result{}
		session, err := (stage{}).pollMachineFlowSession(context.Background(), 0, result,
			func(context.Context) (machineFlowSession, []nico.LifecycleOperationResult, error) {
				calls++
				return nil, nil, failure
			})
		if session != nil || !errors.Is(err, failure) || calls != 1 {
			t.Fatalf("terminal failure retried: session=%v attempts=%d error=%v", session, calls, err)
		}
	}
}

func TestSessionInitializationHonorsDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	calls := 0
	result := &types.Result{}
	session, err := (stage{}).pollMachineFlowSession(ctx, time.Hour, result,
		func(context.Context) (machineFlowSession, []nico.LifecycleOperationResult, error) {
			calls++
			return nil, nil, &nico.MachineFlowAPIError{Retryable: true}
		})
	if session != nil || !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
		t.Fatalf("deadline ignored: session=%v attempts=%d error=%v", session, calls, err)
	}
}
