// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	"strings"
	"testing"
)

func TestQwenLifecycleRegisteredAndDryRun(t *testing.T) {
	old := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = old })
	conf := tasks.WorkflowConfig{}

	conf.Tasks.BuildQwen.Image = "vllm/vllm-openai@sha256:" + strings.Repeat("a", 64)
	conf.Tasks.BuildQwen.Model = "Qwen/Qwen3.8-27B-FP8"
	conf.Tasks.BuildQwen.Revision = strings.Repeat("b", 40)
	conf.Tasks.BuildQwen.StateDir = "/var/tmp/qwen"
	conf.Tasks.BuildQwen.Instance = "demo"
	conf.Tasks.BuildQwen.TimeoutSeconds = 600
	conf.Tasks.DeployQwen.StateDir = "/var/tmp/qwen"
	conf.Tasks.DeployQwen.Instance = "demo"
	conf.Tasks.DeployQwen.TimeoutSeconds = 600
	conf.Tasks.DeployQwen.Namespace = "dante-nvcf-models"
	conf.Tasks.DeployQwen.ModelName = "qwen3.8-27b"
	conf.Tasks.DeployQwen.BackendAddress = "10.0.0.2"
	conf.Tasks.DeployQwen.BackendPort = 8000
	conf.Tasks.DeployQwen.GPUUUID = "GPU-abcd"
	conf.Tasks.DeployQwen.GPUDevice = "/dev/nvidia0"
	conf.Tasks.DeployQwen.MaxModelLen = 1000000
	conf.Tasks.DestroyQwen.StateDir = "/var/tmp/qwen"
	conf.Tasks.DestroyQwen.Instance = "demo"
	conf.Tasks.DestroyQwen.TimeoutSeconds = 600
	conf.Tasks.DestroyQwen.Namespace = "dante-nvcf-models"
	confirmed := true
	conf.Tasks.DestroyQwen.Confirm = &confirmed
	results := tasks.WorkflowResults{}
	for _, name := range []string{"build-qwen", "deploy-qwen", "destroy-qwen"} {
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
	if results.BuildQwen == nil || results.DeployQwen == nil || results.DestroyQwen == nil {
		t.Fatalf("missing task results: %+v", results)
	}
	if results.BuildQwen.Executed || results.DeployQwen.Executed || results.DestroyQwen.Executed {
		t.Fatal("dry-run claimed execution")
	}
}
