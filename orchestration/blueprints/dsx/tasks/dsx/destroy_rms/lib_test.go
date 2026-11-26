// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_rms

import (
	"github.com/creasty/defaults"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_rms/types"
	"testing"
)

func TestDryRunCleanupRetainsDataAndDoesNotProbeRemote(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	conf := types.Config{}
	if err := defaults.Set(&conf); err != nil {
		t.Fatal(err)
	}
	if *conf.SkipIfMicroK8sAbsent {
		t.Fatal("MicroK8s shortcut must be opt-in")
	}
	*conf.SkipIfMicroK8sAbsent = true
	result, err := (Task{conf: conf}).Run(tasks.WorkflowResults{})
	if err != nil {
		t.Fatal(err)
	}
	if result.DestroyRms == nil || result.DestroyRms.Executed || result.DestroyRms.Removed || !result.DestroyRms.DataRetained || result.DestroyRms.Namespace != "rms" {
		t.Fatalf("result=%+v", result.DestroyRms)
	}
}
