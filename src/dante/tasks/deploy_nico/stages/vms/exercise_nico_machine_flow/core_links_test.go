// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestCoreLinkRecoveryDoesNotReplayMachineMutations(t *testing.T) {
	enabled := true
	task := stage{conf: types.Config{
		SiteName: "nico-local-dns-lab", PollIntervalSeconds: 1,
		DiscoveryTimeoutSeconds: 5, RegisterOnly: &enabled,
		DPF: types.DPFConfig{Enabled: &enabled},
	}}
	topology := nico_vm.DefaultManagedHostTopology()
	api, vm := &fakeMachineFlowAPI{}, &fakeMachineFlowVM{}
	enableCalls, observations := 0, 0
	result, err := task.runMachineFlow(context.Background(), newResult(resolvedInputs{
		workingDirectory: "/vm", topology: topology,
	}), api, vm, nil, topology, func(context.Context) error {
		enableCalls++
		return nil
	}, func(ctx context.Context, result *types.Result) error {
		return task.pollExpectedMachineCoreLinks(ctx, 0, result, func(context.Context) ([]nico.LinkedExpectedMachine, error) {
			observations++
			switch observations {
			case 1:
				return nil, fmt.Errorf("inspect NICo Forge API: %w", status.Error(codes.DeadlineExceeded, "endpoint timed out"))
			case 3:
				return nil, fmt.Errorf("observe NICo Expected Machine links: %w", status.Error(codes.Unavailable, "endpoint restarted"))
			case 4:
				return nil, fmt.Errorf("read deadline: %w", context.DeadlineExceeded)
			}
			var links []nico.LinkedExpectedMachine
			for index, expected := range result.ExpectedMachines {
				// First obtain one valid link, then recover the remaining links
				// after transport errors without losing the first observation.
				if (observations == 2 && index != 0) || (observations > 2 && index == 0) {
					continue
				}
				links = append(links, nico.LinkedExpectedMachine{
					ExpectedMachineID: expected.ID, MachineID: fmt.Sprintf("core-machine-%d", index),
					BMCMACAddress: expected.BMCMACAddress, ChassisSerialNumber: expected.ChassisSerial,
				})
			}
			return links, nil
		})
	}, func(context.Context, *types.Result) error {
		return errors.New("register-only must not set boot overrides")
	}, nil)
	if err != nil || !result.Passed || observations != 5 {
		t.Fatalf("passed=%v observations=%d error=%v", result.Passed, observations, err)
	}
	if api.ensureCalls != 3 || enableCalls != 1 || vm.rearmCalls != 0 || api.powerCalls != 0 || api.validationCalls != 0 {
		t.Fatalf("mutations: enrollment=%d enable=%d rearm=%d power=%d validation=%d", api.ensureCalls, enableCalls, vm.rearmCalls, api.powerCalls, api.validationCalls)
	}
	for _, expected := range result.ExpectedMachines {
		if expected.CoreMachineCandidateID == "" || expected.MachineID != "" {
			t.Fatalf("incorrect identity evidence: %+v", expected)
		}
	}
	retries, linked := 0, 0
	for _, transition := range result.Transitions {
		switch transition.State {
		case "ObservationRetry":
			retries++
		case "CoreMachineLinked":
			linked++
		}
	}
	if retries != 3 || linked != 3 {
		t.Fatalf("missing recovery evidence: retries=%d linked=%d", retries, linked)
	}
}

func TestCoreLinkPollingStopsOnTerminalReadError(t *testing.T) {
	for _, code := range []codes.Code{codes.Unauthenticated, codes.PermissionDenied, codes.InvalidArgument, codes.Unimplemented, codes.Unknown, codes.Canceled} {
		t.Run(code.String(), func(t *testing.T) {
			calls := 0
			failure := fmt.Errorf("inspect NICo Forge API: %w", status.Error(code, "terminal failure"))
			err := (stage{}).pollExpectedMachineCoreLinks(context.Background(), 0, &types.Result{}, func(context.Context) ([]nico.LinkedExpectedMachine, error) {
				calls++
				return nil, failure
			})
			if !errors.Is(err, failure) || calls != 1 {
				t.Fatalf("observations=%d error=%v", calls, err)
			}
		})
	}
}

func TestCoreLinkPollingHonorsDeadlineAndCancellation(t *testing.T) {
	t.Run("deadline while waiting after transient failure", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		calls := 0
		err := (stage{}).pollExpectedMachineCoreLinks(ctx, time.Hour, &types.Result{}, func(context.Context) ([]nico.LinkedExpectedMachine, error) {
			calls++
			return nil, status.Error(codes.Unavailable, "endpoint restarting")
		})
		if !errors.Is(err, context.DeadlineExceeded) || calls != 1 || !strings.Contains(err.Error(), "ObservationRetry") {
			t.Fatalf("observations=%d error=%v", calls, err)
		}
	})
	t.Run("canceled before observation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := (stage{}).pollExpectedMachineCoreLinks(ctx, 0, &types.Result{}, func(context.Context) ([]nico.LinkedExpectedMachine, error) {
			t.Fatal("observation called after cancellation")
			return nil, nil
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error=%v", err)
		}
	})
	t.Run("canceled during observation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		calls := 0
		err := (stage{}).pollExpectedMachineCoreLinks(ctx, time.Hour, &types.Result{}, func(context.Context) ([]nico.LinkedExpectedMachine, error) {
			calls++
			cancel()
			return nil, status.Error(codes.DeadlineExceeded, "read timed out")
		})
		if !errors.Is(err, context.Canceled) || calls != 1 {
			t.Fatalf("observations=%d error=%v", calls, err)
		}
	})
}
