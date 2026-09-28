// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	"gopkg.in/yaml.v3"
)

func TestMigratedNicoWorkflowsUseRegisteredTasks(t *testing.T) {
	for _, name := range []string{
		"ci/workspaces/dsx/dante.yaml",
		"docs/examples/dsx/dante-nico-vms.yaml",
		"docs/examples/dsx/nico-simulator-factory/dante.yaml",
	} {
		t.Run(name, func(t *testing.T) {
			conf, err := config.LoadWorkflowConfig(filepath.Join("../../..", name))
			if err != nil {
				t.Fatal(err)
			}
			for workflow, invocations := range conf.Workflows {
				for _, invocation := range invocations {
					init, ok := initFuncNames[invocation.Name]
					if !ok {
						t.Fatalf("%s uses unregistered task %s", workflow, invocation.Name)
					}
					stepConfig, err := conf.WithTaskInvocationConfig(invocation)
					if err != nil {
						t.Fatalf("%s/%s config: %v", workflow, invocation.Name, err)
					}
					if _, err := init(stepConfig); err != nil {
						t.Fatalf("%s/%s init: %v", workflow, invocation.Name, err)
					}
				}
			}
		})
	}
}

// Run the documented VM example with real stage selection and dry-run clients.
// The existing NICo control plane, cluster, registry and source must be retained.
func TestNicoVMExampleOnlyRunsVMLifecycle(t *testing.T) {
	results := runNicoExampleDryRun(t, "docs/examples/dsx/dante-nico-vms.yaml", "deploy-and-destroy-nico-vms")
	if results.DeployNico == nil || results.DestroyNico == nil {
		t.Fatal("the VM example did not complete deployment and cleanup")
	}
	assertOnlyNicoStageResults(t, *results.DeployNico, "InstallNicoVmPrereqs", "DeployNicoVms", "ExerciseNicoMachineFlow")
	assertOnlyNicoStageResults(t, *results.DestroyNico, "DeregisterNicoMachines", "DestroyNicoVms", "UninstallNicoVmPrereqs")
	cleanup := results.DestroyNico.DeregisterNicoMachines
	if cleanup.DeregisterAll {
		t.Fatal("VM cleanup must not remove unrelated machines from the existing site")
	}
	created := map[string]bool{}
	for _, machine := range results.DeployNico.ExerciseNicoMachineFlow.ExpectedMachines {
		if machine.Created {
			created[machine.ID] = true
		}
	}
	for _, id := range cleanup.CandidateExpectedMachineIDs {
		if !created[id] {
			t.Errorf("cleanup selected machine %s that this workflow did not create", id)
		}
	}
}

func TestNicoOpenAPIWorkflowsOnlyManageDocumentation(t *testing.T) {
	t.Run("serve", func(t *testing.T) {
		results := runNicoExampleDryRun(t, "ci/workspaces/dsx/dante.yaml", "serve-nico-openapi")
		if results.DeployNico == nil {
			t.Fatal("OpenAPI deployment did not run")
		}
		assertOnlyNicoStageResults(t, *results.DeployNico, "CheckoutNicoSource", "DeployNicoOpenapi")
	})
	t.Run("destroy", func(t *testing.T) {
		results := runNicoExampleDryRun(t, "ci/workspaces/dsx/dante.yaml", "destroy-nico-openapi-only")
		if results.DestroyNico == nil {
			t.Fatal("OpenAPI cleanup did not run")
		}
		assertOnlyNicoStageResults(t, *results.DestroyNico, "DestroyNicoOpenapi")
	})
}

func TestNicoCIExampleDryRun(t *testing.T) {
	results := runNicoExampleDryRun(t, "ci/workspaces/dsx/dante.yaml", "deploy-and-destroy-nico-microk8s")
	if results.DeployNico == nil || results.DeployNico.NicoAddMachineATronInstance == nil ||
		results.PopulateMockAifactoryData == nil || results.DestroyMockAifactoryData == nil ||
		results.DestroyNico == nil || results.DestroyNico.DestroyNicoMicrok8s == nil {
		t.Fatal("the CI workflow did not complete its simulator, mock-data and cluster lifecycle")
	}
}

func runNicoExampleDryRun(t *testing.T, filename, workflow string) tasks.WorkflowResults {
	t.Helper()
	workspace := t.TempDir()
	source, err := os.ReadFile(filepath.Join("../../..", filename))
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := yaml.Unmarshal(source, &document); err != nil {
		t.Fatal(err)
	}
	global := document["global"].(map[string]any)
	global["exec_mode"] = "dry-run"
	global["reporter"] = map[string]any{
		"output_mode": "file",
		"file":        map[string]any{"directory": filepath.Join(workspace, "engine")},
	}
	iac, err := filepath.Abs("../../../iac")
	if err != nil {
		t.Fatal(err)
	}
	document["tofu"] = map[string]any{"iac_directory": iac}
	validation, err := yaml.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(workspace, "dante.yaml")
	if err := os.WriteFile(configPath, validation, 0o600); err != nil {
		t.Fatal(err)
	}
	conf, err := config.LoadWorkflowConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	previousMode, previousRecord := danteexec.DefaultExecMode, danteexec.DefaultRecordFile
	danteexec.DefaultExecMode = "dry-run"
	danteexec.DefaultRecordFile = filepath.Join(workspace, "actions.jsonl")
	t.Cleanup(func() {
		danteexec.DefaultExecMode, danteexec.DefaultRecordFile = previousMode, previousRecord
	})
	var results tasks.WorkflowResults
	for _, invocation := range conf.Workflows[workflow] {
		stepConfig, err := conf.WithTaskInvocationConfig(invocation)
		if err != nil {
			t.Fatal(err)
		}
		init, ok := initFuncNames[invocation.Name]
		if !ok {
			t.Fatalf("unregistered task %s", invocation.Name)
		}
		task, err := init(stepConfig)
		if err != nil {
			t.Fatal(err)
		}
		results, err = task.Run(results)
		if err != nil {
			t.Fatalf("%s: %v", invocation.Name, err)
		}
	}
	return results
}

func assertOnlyNicoStageResults(t *testing.T, result any, selected ...string) {
	t.Helper()
	want := make(map[string]bool, len(selected))
	for _, name := range selected {
		want[name] = true
	}
	value := reflect.ValueOf(result)
	for i := 0; i < value.NumField(); i++ {
		name := value.Type().Field(i).Name
		if ran := !value.Field(i).IsNil(); ran != want[name] {
			t.Errorf("%s ran=%t, want %t", name, ran, want[name])
		}
	}
}
