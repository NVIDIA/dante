// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"errors"
	"reflect"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/tasks"
)

// Exercise the actual generated teardown graph and engine failure policy with
// synthetic tasks. No failed caller/service cleanup may reach cluster removal.
func TestRMSTeardownStopsAfterCallerOrServiceFailure(t *testing.T) {
	// The canonical graph is the DPF lab, whose template carries no mock
	// AI factory demo data, so teardown starts with the NICo applications.
	testRMSTeardownStopsAfterFailure(t, "../../../ci/dsx-nico-workspace/rms-stratumsim/canonical/dante-nico-rms-stratumsim.yaml",
		[]string{"destroy-nico/applications", "destroy-rms", "destroy-stratum-sim", "destroy-nico/infrastructure"})
}

// The control-plane-only graph still carries the mock AI factory demo data,
// which must be removed before the NICo databases it lives in.
func TestRMSTeardownWithMockDataStopsAfterCallerOrServiceFailure(t *testing.T) {
	testRMSTeardownStopsAfterFailure(t, "../../../ci/dsx-nico-workspace/rms-stratumsim/no-vm-lifecycle/dante-nico-rms-stratumsim.yaml",
		[]string{"destroy-mock-aifactory-data", "destroy-nico/applications", "destroy-rms", "destroy-stratum-sim", "destroy-nico/infrastructure"})
}

func testRMSTeardownStopsAfterFailure(t *testing.T, workspace string, order []string) {
	for _, failAt := range order[:len(order)-1] {
		testRMSTeardownCase(t, workspace, order, failAt)
	}
	testRMSTeardownCase(t, workspace, order, "")
}

func testRMSTeardownCase(t *testing.T, workspace string, order []string, failAt string) {
	name := failAt
	if name == "" {
		name = "success"
	}
	t.Run(name, func(t *testing.T) {
		conf, err := config.LoadWorkflowConfig(workspace)
		if err != nil {
			t.Fatal(err)
		}
		exitOnSuggestion := false
		conf.WorkflowName = "destroy-nico-rms-stratumsim"
		conf.ReportDir = t.TempDir()
		conf.Global = tasks.GlobalConfig{Environment: tasks.EnvironmentNoop, ExitOnSuggestion: &exitOnSuggestion}
		failure := errors.New("synthetic cleanup failure")
		var ran []string
		for _, taskName := range []string{"destroy-mock-aifactory-data", "destroy-nico", "destroy-rms", "destroy-stratum-sim"} {
			previous := initFuncNames[taskName]
			t.Cleanup(func() { initFuncNames[taskName] = previous })
			initFuncNames[taskName] = func(invocation tasks.WorkflowConfig) (tasks.Task, error) {
				label := taskName
				if taskName == "destroy-nico" {
					label += "/" + invocation.Tasks.DestroyNico.Phase
					if invocation.Tasks.DestroyNico.BestEffort == nil || *invocation.Tasks.DestroyNico.BestEffort {
						t.Fatal("NICo teardown must stop after a stage fails")
					}
				}
				if taskName == "destroy-rms" && invocation.Tasks.DestroyRms.ClientsDetached != nil && *invocation.Tasks.DestroyRms.ClientsDetached {
					t.Fatal("RMS teardown disabled its live caller check")
				}
				return recordingTask{name: taskName, run: func() error {
					ran = append(ran, label)
					if label == failAt {
						return failure
					}
					return nil
				}}, nil
			}
		}
		t.Cleanup(func() {
			stats.ResetProvider()
			_ = stats.RestoreSnapshot(nil)
		})
		_, err = executeTasks(conf.WorkflowName, conf)
		if (err != nil) != (failAt != "") {
			t.Fatalf("failure=%q: got %v", failAt, err)
		}
		want := order
		for i, label := range order {
			if label == failAt {
				want = order[:i+1]
				break
			}
		}
		if !reflect.DeepEqual(ran, want) {
			t.Fatalf("failure=%q: executed %v, want %v", failAt, ran, want)
		}
	})
}
