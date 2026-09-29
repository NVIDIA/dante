// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico

import (
	"errors"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	"github.com/nvidia/dante/src/dante/tasks/destroy_nico/types"
)

func TestPhasedCleanupRetrySkipsOnlyDeletedRESTAPI(t *testing.T) {
	conf := types.Config{Phase: types.PhaseApplications, VMLifecycle: phaseBool(true)}
	conf.DeregisterNicoMachines.DeregisterAll = phaseBool(true)
	conf.DestroyNicoVms.CleanupExpectedMachines = phaseBool(true)
	task := Task{conf: conf}
	first, err := task.preparePhasedCleanup(func() (bool, error) { return false, nil })
	if err != nil || enabled(first.conf.DeregisterNicoMachines.Skip) || !enabled(first.conf.DestroyNicoVms.CleanupExpectedMachines) {
		t.Fatalf("first teardown must retain API cleanup: %v", err)
	}
	// With the REST namespace gone after a successful application phase, a
	// fresh invocation must pass deregistration without opening API forwards
	// or loading a source checkout. Continue all the ordinary cleanup stages.
	retry, err := task.preparePhasedCleanup(func() (bool, error) { return true, nil })
	if err != nil {
		t.Fatal(err)
	}
	if !enabled(retry.conf.DeregisterNicoMachines.Skip) || enabled(retry.conf.DestroyNicoVms.CleanupExpectedMachines) ||
		enabled(retry.conf.DestroyNicoVms.Skip) || enabled(retry.conf.DestroyNicoRest.Skip) || enabled(retry.conf.DestroyNicoCore.Skip) {
		t.Fatal("retry must skip only HTTP operations, keeping VM and release cleanup")
	}
	var cleanupReached bool
	var deregister step
	for _, candidate := range retry.steps(&stages.Results{}) {
		if candidate.name == "deregister-nico-machines" {
			deregister = candidate
		}
	}
	if deregister.run == nil {
		t.Fatal("retry dropped deregistration stage instead of configuring it")
	}
	if err := runSteps([]step{deregister, {name: "remaining-cleanup", run: func() error { cleanupReached = true; return nil }}}, false); err != nil || !cleanupReached {
		t.Fatalf("retry attempted absent API or failed to reach cleanup: %v", err)
	}
	if enabled(task.conf.DeregisterNicoMachines.Skip) || !enabled(task.conf.DestroyNicoVms.CleanupExpectedMachines) {
		t.Fatal("retry mutated the original task config")
	}
}

func TestPhasedCleanupRejectsUnreachableCluster(t *testing.T) {
	failure := errors.New("Kubernetes RBAC or connection failure")
	for _, bestEffort := range []bool{false, true} {
		task := Task{conf: types.Config{Phase: types.PhaseApplications, VMLifecycle: phaseBool(true), BestEffort: phaseBool(bestEffort)}}
		prepared, err := task.preparePhasedCleanup(func() (bool, error) { return false, failure })
		if !errors.Is(err, failure) || enabled(prepared.conf.DeregisterNicoMachines.Skip) {
			t.Fatalf("best_effort=%v treated uncertainty as API absence: %v", bestEffort, err)
		}
	}
}

func TestDeferredDPFVMAPICleanupAndUnchangedStandalone(t *testing.T) {
	conf := types.Config{Phase: types.PhaseInfrastructure, VMLifecycle: phaseBool(true), DPFLifecycle: types.DPFLifecycleConfig{Enabled: phaseBool(true)}}
	prepared, err := (Task{conf: conf}).preparePhasedCleanup(func() (bool, error) { return true, nil })
	if err != nil || enabled(prepared.conf.DestroyNicoVms.CleanupExpectedMachines) || enabled(prepared.conf.DestroyNicoVms.Skip) {
		t.Fatalf("DPF VM cleanup must survive the earlier API removal: %v", err)
	}
	for _, phase := range []string{"", types.PhaseAll} {
		conf.Phase = phase
		if _, err := (Task{conf: conf}).preparePhasedCleanup(func() (bool, error) {
			t.Fatal("standalone teardown must preserve its existing behavior")
			return false, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
