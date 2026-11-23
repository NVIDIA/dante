// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_local_identity

import (
	"strings"
	"testing"

	"github.com/creasty/defaults"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_local_identity/types"
)

func config(t *testing.T) types.Config {
	t.Helper()
	var conf types.Config
	if err := defaults.Set(&conf); err != nil {
		t.Fatal(err)
	}
	return conf
}

func TestDryRunReportsTheTeardownWithoutConnecting(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	conf := config(t)
	purge := true
	conf.Purge = &purge
	result, err := Task{conf: conf}.Run(tasks.WorkflowResults{})
	if err != nil {
		t.Fatal(err)
	}
	got := result.DestroyLocalIdentity
	if got == nil || got.Validation != "dry-run" || !got.Purge || got.DataDir != "/var/lib/dante/local-identity" || len(got.Containers) != 2 {
		t.Fatalf("result = %+v", got)
	}
}

func TestDefaultsKeepTheData(t *testing.T) {
	conf := config(t)
	if conf.Purge == nil || *conf.Purge || conf.DataDir != "/var/lib/dante/local-identity" {
		t.Fatalf("defaults = %+v", conf)
	}
}

func TestUnsafeDataDirIsRefusedBeforeConnecting(t *testing.T) {
	conf := config(t)
	conf.DataDir = "/"
	workflow := tasks.WorkflowConfig{}
	workflow.Tasks.DestroyLocalIdentity = conf
	if _, err := InitTask(workflow); err == nil || !strings.Contains(err.Error(), "data_dir") {
		t.Fatalf("init: err = %v", err)
	}
	_, err := Task{conf: conf}.Run(tasks.WorkflowResults{})
	if err == nil || !strings.Contains(err.Error(), "data_dir") {
		t.Fatalf("err = %v", err)
	}
}

func TestSkipLeavesResultsUnchanged(t *testing.T) {
	conf := config(t)
	skip := true
	conf.Skip = &skip
	result, err := Task{conf: conf}.Run(tasks.WorkflowResults{})
	if err != nil || result.DestroyLocalIdentity != nil {
		t.Fatalf("result = %+v, err = %v", result.DestroyLocalIdentity, err)
	}
}
