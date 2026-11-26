// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_dpf

import (
	"path/filepath"
	"strings"
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	dntypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"

	"github.com/nvidia/dante/src/dante/pkg/config"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	buildtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/prepare_nico_dpf/types"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow"
	installtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/install_nico_vm_prereqs/types"
	destroystages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	"github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/destroy_nico_vms"
)

// TestDPFLifecycleDryRun drives the DPF stages the way deploy-nico and
// destroy-nico chain them. It reads the stage configuration from the
// deploy-nico and destroy-nico blocks of the DPF example workspace.
func TestDPFLifecycleDryRun(t *testing.T) {
	t.Setenv("NICO_DEV_CLIENT_SECRET", "synthetic-dpf-client-credential")
	t.Setenv("NICO_DEV_ADMIN_PASSWORD", "synthetic-dpf-admin-credential")
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	conf, err := config.LoadWorkflowConfig(filepath.Join("..", "..", "..", "..", "..", "..", "..", "docs", "examples", "dsx", "dante-nico-dpf.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	deploy := conf.Tasks.DeployNico
	results := &stages.Results{Result: dntypes.Result{
		BuildNicoImages:      &buildtypes.Result{DPFEnabled: true, SourcePath: deploy.BuildNicoImages.SourcePath, Registry: deploy.BuildNicoImages.Registry, Tag: deploy.BuildNicoImages.Tag, DPFCharts: []string{"nico-host-1:5000/nico/nico-dpu-agent:0.1.0"}},
		InstallNicoVmPrereqs: &installtypes.Result{WorkingDirectory: deploy.InstallNicoVmPrereqs.WorkingDirectory, VMBinarySource: "dante-bundled-binary"},
	}}
	if _, err := Run(conf, deploy.PrepareNicoDpf, results); err != nil {
		t.Fatalf("prepare-nico-dpf: %v", err)
	}
	if _, err := deploy_nico_vms.Run(conf, deploy.DeployNicoVms, results); err != nil {
		t.Fatalf("deploy-nico-vms: %v", err)
	}
	if _, err := exercise_nico_machine_flow.Run(conf, deploy.ExerciseNicoMachineFlow, results); err != nil {
		t.Fatalf("exercise-nico-machine-flow: %v", err)
	}
	teardown := &destroystages.Results{Deploy: results.Result, Workflow: results.Workflow}
	if _, err := destroy_nico_vms.Run(conf, conf.Tasks.DestroyNico.DestroyNicoVms, teardown); err != nil {
		t.Fatalf("destroy-nico-vms: %v", err)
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
	if !teardown.DestroyNicoVms.StackRemoved || teardown.DestroyNicoVms.DaemonRemoved || teardown.DestroyNicoVms.WorkspaceRemoved {
		t.Fatal("DPF cleanup must retain the runtime and workspace")
	}
}

func TestDisabledDPFTasksDoNotNeedConnection(t *testing.T) {
	results := &stages.Results{}
	result, err := Run(tasks.WorkflowConfig{}, types.Config{}, results)
	if err != nil {
		t.Fatal(err)
	}
	if result != nil || results.PrepareNicoDpf != nil {
		t.Fatal("disabled DPF stage changed results")
	}
}
