// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deregister_nico_machines

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/deregister_nico_machines/types"
)

type machineFlowSession interface {
	FindSite(context.Context, string) (nico.MachineFlowSite, nico.LifecycleOperationResult, error)
	ListExpectedMachines(context.Context, string) ([]nico.ExpectedMachine, nico.LifecycleOperationResult, error)
	DeleteExpectedMachine(context.Context, string) (nico.LifecycleOperationResult, error)
}

func configuredExpectedMachineIDs(conf types.Config, results *stages.Results) []string {
	ids := append([]string(nil), conf.ExpectedMachineIDs...)
	if results.Deploy.ExerciseNicoMachineFlow != nil {
		for _, machine := range results.Deploy.ExerciseNicoMachineFlow.ExpectedMachines {
			if machine.Created {
				ids = append(ids, machine.ID)
			}
		}
	}
	return uniqueNonempty(ids)
}

func uniqueNonempty(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func (t stage) resolveAllCandidates(ctx context.Context, result *types.Result, session machineFlowSession) ([]string, error) {
	timeout := t.conf.DiscoveryTimeoutSeconds
	if timeout <= 0 {
		timeout = 900
	}
	interval := t.conf.PollIntervalSeconds
	if interval <= 0 {
		interval = 5
	}
	discoveryCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	var site nico.MachineFlowSite
	for {
		resolved, operation, err := session.FindSite(discoveryCtx, t.conf.SiteName)
		appendOperation(result, operation)
		if err == nil {
			site = resolved
			break
		}
		if !nico.IsRetryableMachineFlowReadError(err) {
			return nil, fmt.Errorf("resolve exact NICo Site: %w", err)
		}
		select {
		case <-discoveryCtx.Done():
			return nil, fmt.Errorf("resolve exact NICo Site: %w", discoveryCtx.Err())
		case <-time.After(time.Duration(interval) * time.Second):
		}
	}
	result.SiteID, result.SiteName = site.ID, site.Name
	machines, operation, err := session.ListExpectedMachines(ctx, site.ID)
	appendOperation(result, operation)
	if err != nil {
		return nil, fmt.Errorf("list Expected Machines for Site %s: %w", site.ID, err)
	}
	ids := make([]string, 0, len(machines))
	for _, machine := range machines {
		ids = append(ids, machine.ID)
	}
	return uniqueNonempty(ids), nil
}

func deleteCandidates(ctx context.Context, result *types.Result, session machineFlowSession, ids []string) error {
	result.CandidateExpectedMachineIDs = append([]string(nil), ids...)
	for _, id := range ids {
		operation, err := session.DeleteExpectedMachine(ctx, id)
		appendOperation(result, operation)
		if err != nil {
			return fmt.Errorf("delete Expected Machine %s: %w", id, err)
		}
		result.RemovedExpectedMachineIDs = append(result.RemovedExpectedMachineIDs, id)
	}
	return nil
}

func appendOperation(result *types.Result, operation nico.LifecycleOperationResult) {
	result.Operations = append(result.Operations, types.OperationResult{
		Name: operation.Name, Method: operation.Method, Path: operation.Path,
		StatusCode: operation.StatusCode, ResourceType: operation.ResourceType,
		ResourceID: operation.ResourceID, Passed: operation.Passed, Message: operation.Message,
	})
}
