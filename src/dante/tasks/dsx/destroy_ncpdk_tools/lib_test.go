// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ncpdk_tools

import (
	"testing"

	"github.com/creasty/defaults"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_ncpdk_tools/types"
)

func config(t *testing.T) types.Config {
	t.Helper()
	var conf types.Config
	if err := defaults.Set(&conf); err != nil {
		t.Fatal(err)
	}
	return conf
}

func TestInitTaskRefusesADirCloseToTheRoot(t *testing.T) {
	var workflow tasks.WorkflowConfig
	workflow.Tasks.DestroyNcpdkTools = config(t)
	if _, err := InitTask(workflow); err != nil {
		t.Fatal(err)
	}
	workflow.Tasks.DestroyNcpdkTools.Dir = "/var"
	if _, err := InitTask(workflow); err == nil {
		t.Fatal("dir /var accepted")
	}
	skip := true
	workflow.Tasks.DestroyNcpdkTools.Skip = &skip
	if _, err := InitTask(workflow); err != nil {
		t.Fatalf("a skipped task was checked: %v", err)
	}
}

func TestDryRunReportsTheRecordWithoutTheHost(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	result, err := Task{conf: config(t)}.Run(tasks.WorkflowResults{})
	if err != nil || result.DestroyNcpdkTools == nil || result.DestroyNcpdkTools.Validation != "dry-run" ||
		result.DestroyNcpdkTools.Record != "/var/lib/dante/ncpdk/.dante-ncpdk-tools.json" {
		t.Fatalf("result = %+v, err = %v", result.DestroyNcpdkTools, err)
	}
}
