// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	coretypes "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_core/types"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/types"
)

func phaseBool(value bool) *bool { return &value }

func phaseStepNames(conf types.Config) []string {
	var names []string
	for _, step := range (Task{conf: conf}).steps(&stages.Results{}) {
		names = append(names, step.name)
	}
	return names
}

func TestTeardownPhasesPreserveDefaultDependencyOrder(t *testing.T) {
	for _, vm := range []bool{false, true} {
		for _, dpf := range []bool{false, true} {
			for _, backend := range []string{types.ClusterBackendMicroK8s, types.ClusterBackendK3s} {
				t.Run(fmt.Sprintf("vm=%t/dpf=%t/%s", vm, dpf, backend), func(t *testing.T) {
					conf := types.Config{ClusterBackend: backend, VMLifecycle: phaseBool(vm), DPFLifecycle: types.DPFLifecycleConfig{Enabled: phaseBool(dpf)}}
					all := phaseStepNames(conf)
					conf.Phase = types.PhaseApplications
					applications := phaseStepNames(conf)
					conf.Phase = types.PhaseInfrastructure
					infrastructure := phaseStepNames(conf)
					if !reflect.DeepEqual(all, append(append([]string{}, applications...), infrastructure...)) {
						t.Fatalf("phasing changed the default teardown order: all=%v applications=%v infrastructure=%v", all, applications, infrastructure)
					}
					if applications[len(applications)-1] != "destroy-nico-core" || infrastructure[0] != "destroy-nico-prerequisites" {
						t.Fatalf("application/cluster teardown boundary is wrong: %v / %v", applications, infrastructure)
					}
					for _, name := range applications {
						if name == "destroy-nico-microk8s" || name == "destroy-nico-lab" || name == "destroy-nico-registry" {
							t.Fatalf("applications removed infrastructure before attached services: %s", name)
						}
					}
				})
			}
		}
	}
}

func TestTeardownPhaseValidation(t *testing.T) {
	for _, phase := range []string{"", types.PhaseAll, types.PhaseApplications, types.PhaseInfrastructure, "typo"} {
		conf := tasks.WorkflowConfig{Tasks: tasks.TasksConfig{DestroyNico: types.Config{ClusterBackend: types.ClusterBackendMicroK8s, Phase: phase}}}
		_, err := InitTask(conf)
		if (err != nil) != (phase == "typo") {
			t.Errorf("phase %q: %v", phase, err)
		}
	}
}

func TestInfrastructurePhasePreservesApplicationResults(t *testing.T) {
	conf := types.Config{Phase: types.PhaseInfrastructure, ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: phaseBool(true)}
	conf.DestroyNicoPrerequisites.Skip = phaseBool(true)
	conf.DestroyNicoLab.Skip = phaseBool(true)
	conf.DestroyNicoMicrok8s.Skip = phaseBool(true)
	conf.DestroyNicoRegistry.Skip = phaseBool(true)
	conf.UninstallNicoVmPrereqs.Skip = phaseBool(true)
	conf.AnalyzeNicoRun.Skip = phaseBool(true)
	previous := &coretypes.Result{Release: "nico", Removed: true}
	results := tasks.WorkflowResults{DestroyNico: &types.Result{DestroyNicoCore: previous}}
	actual, err := (Task{conf: conf}).Run(results)
	if err != nil {
		t.Fatal(err)
	}
	if actual.DestroyNico == nil || actual.DestroyNico.DestroyNicoCore != previous {
		t.Fatal("the second teardown invocation discarded application cleanup evidence")
	}
}

func TestTeardownStopsAfterApplicationFailure(t *testing.T) {
	failure := errors.New("NICo caller removal failed")
	for _, bestEffort := range []bool{false, true} {
		var ran []string
		stages := []step{
			{name: "destroy-nico-rest", run: func() error { ran = append(ran, "rest"); return failure }},
			{name: "destroy-nico-core", run: func() error { ran = append(ran, "core"); return nil }},
		}
		if err := runSteps(stages, bestEffort); !errors.Is(err, failure) {
			t.Fatalf("application failure was lost: %v", err)
		}
		want := []string{"rest"}
		if bestEffort {
			want = append(want, "core")
		}
		if !reflect.DeepEqual(ran, want) {
			t.Fatalf("best_effort=%t ran %v, want %v", bestEffort, ran, want)
		}
	}
}
