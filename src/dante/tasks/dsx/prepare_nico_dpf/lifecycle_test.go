// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_dpf

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	buildtypes "github.com/nvidia/dante/src/dante/tasks/dsx/build_nico_images/types"
	"github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_vms"
	"github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_vms"
	"github.com/nvidia/dante/src/dante/tasks/dsx/exercise_nico_machine_flow"
	installtypes "github.com/nvidia/dante/src/dante/tasks/dsx/install_nico_vm_prereqs/types"
)

func TestDPFLifecycleDryRun(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	conf, err := config.LoadWorkflowConfig(filepath.Join("..", "..", "..", "..", "..", "docs", "examples", "dsx", "dante-nico-dpf.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	results := tasks.WorkflowResults{
		BuildNicoImages:      &buildtypes.Result{DPFEnabled: true, SourcePath: conf.Tasks.BuildNicoImages.SourcePath, Registry: conf.Tasks.BuildNicoImages.Registry, Tag: conf.Tasks.BuildNicoImages.Tag, DPFCharts: []string{"nico-host-1:5000/nico/nico-dpu-agent:0.1.0"}},
		InstallNicoVmPrereqs: &installtypes.Result{WorkingDirectory: conf.Tasks.InstallNicoVmPrereqs.WorkingDirectory, VMBinarySource: "dante-bundled-binary"},
	}
	for _, init := range []func(tasks.WorkflowConfig) (tasks.Task, error){InitTask, deploy_nico_vms.InitTask, exercise_nico_machine_flow.InitTask, destroy_nico_vms.InitTask} {
		task, err := init(conf)
		if err != nil {
			t.Fatal(err)
		}
		results, err = task.Run(results)
		if err != nil {
			t.Fatalf("%s: %v", task.GetName(), err)
		}
	}
	prepared := results.PrepareNicoDpf
	if prepared.DPUInterface != "nico-vm-oob" || prepared.DPUClusterVIP != "192.168.50.232" || len(prepared.AssetSHA256) != 64 || !strings.HasSuffix(prepared.StackPath, "/examples/nico-local-dpf/vm.yaml") {
		t.Fatalf("unexpected preparation result: %#v", prepared)
	}
	if results.DeployNicoVms.VMCount != 13 || results.DeployNicoVms.MachineCount != 3 || !results.DeployNicoVms.DPFEnabled {
		t.Fatalf("incorrect topology: %#v", results.DeployNicoVms)
	}
	if results.DeployNicoVms.ManagedHosts[0].HostName != "nico-local-dpf-host-1" {
		t.Fatal("legacy VM names leaked into DPF results")
	}
	if len(results.ExerciseNicoMachineFlow.ExpectedMachines) != 3 || results.ExerciseNicoMachineFlow.Power != nil {
		t.Fatalf("DPF enrollment must stop before the non-DPF power lifecycle: %#v", results.ExerciseNicoMachineFlow)
	}
	if results.ExerciseNicoMachineFlow.DPF == nil || results.ExerciseNicoMachineFlow.DPF.ReadyDPUs != 3 || !results.ExerciseNicoMachineFlow.DPF.Verified {
		t.Fatal("DPF provisioning result missing")
	}
	if !results.DestroyNicoVms.StackRemoved || results.DestroyNicoVms.DaemonRemoved || results.DestroyNicoVms.WorkspaceRemoved {
		t.Fatal("DPF cleanup must retain the runtime and workspace")
	}
}

func TestDisabledDPFTasksDoNotNeedConnection(t *testing.T) {
	for _, init := range []func(tasks.WorkflowConfig) (tasks.Task, error){InitTask} {
		task, err := init(tasks.WorkflowConfig{})
		if err != nil {
			t.Fatal(err)
		}
		result, err := task.Run(tasks.WorkflowResults{})
		if err != nil {
			t.Fatal(err)
		}
		if result.PrepareNicoDpf != nil {
			t.Fatal("disabled DPF task changed results")
		}
	}
}
