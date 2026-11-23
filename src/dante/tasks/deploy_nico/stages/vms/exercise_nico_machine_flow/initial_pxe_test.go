// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"errors"
	"testing"
	"time"

	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
)

func TestInitialPXERecoveryPrecedesDiscoveryAndFailureStopsPolling(t *testing.T) {
	for _, fails := range []bool{false, true} {
		calls := 0
		failure := errors.New("power response is uncertain")
		task := stage{recoverInitialPXE: func(context.Context) error {
			calls++
			if fails {
				return failure
			}
			return nil
		}}
		api := &fakeMachineFlowAPI{beforeExpected: func() error {
			if calls != 1 {
				t.Fatal("discovery ran before guarded PXE recovery")
			}
			return nil
		}}
		result := &types.Result{ExpectedMachines: []types.ExpectedMachineResult{{ID: "expected-1", Name: "nico-local-dpf-host-1"}}}
		err := task.pollExpectedMachineAssociations(context.Background(), time.Millisecond, result, api)
		if calls != 1 || (fails && (!errors.Is(err, failure) || api.expectedCalls != 0)) || (!fails && err != nil) {
			t.Fatalf("fails=%v calls=%d observations=%d err=%v", fails, calls, api.expectedCalls, err)
		}
	}
}
