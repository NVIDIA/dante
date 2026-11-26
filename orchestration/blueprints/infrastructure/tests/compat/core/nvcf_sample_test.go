// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	"testing"
)

func TestNVCFSampleLifecycleRegisteredAndDryRun(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = old })
	conf := tasks.WorkflowConfig{}
	conf.Tasks.BuildNvcfSample.SourcePath = "/opt/nvcf"
	conf.Tasks.BuildNvcfSample.StateDir = "/var/tmp/sample"
	conf.Tasks.BuildNvcfSample.Instance = "demo"
	conf.Tasks.BuildNvcfSample.TimeoutSeconds = 600
	conf.Tasks.DeployNvcfSample.StateDir = "/var/tmp/sample"
	conf.Tasks.DeployNvcfSample.Instance = "demo"
	conf.Tasks.DeployNvcfSample.TimeoutSeconds = 600
	conf.Tasks.DestroyNvcfSample.StateDir = "/var/tmp/sample"
	conf.Tasks.DestroyNvcfSample.Instance = "demo"
	conf.Tasks.DestroyNvcfSample.TimeoutSeconds = 600
	confirmed := true
	conf.Tasks.DestroyNvcfSample.Confirm = &confirmed
	results := tasks.WorkflowResults{}
	for _, name := range []string{"build-nvcf-sample", "deploy-nvcf-sample", "destroy-nvcf-sample"} {
		init, ok := initFuncNames[name]
		if !ok {
			t.Fatalf("unregistered task %s", name)
		}
		task, err := init(conf)
		if err != nil {
			t.Fatal(err)
		}
		results, err = task.Run(results)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if results.BuildNvcfSample == nil || results.DeployNvcfSample == nil || results.DestroyNvcfSample == nil {
		t.Fatalf("missing task results: %+v", results)
	}
	if results.BuildNvcfSample.Executed || results.DeployNvcfSample.Executed || results.DestroyNvcfSample.Executed {
		t.Fatal("dry-run claimed execution")
	}
}
