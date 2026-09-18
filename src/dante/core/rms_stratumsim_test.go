// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	"gopkg.in/yaml.v3"
)

// Exercise the documented workflow through the real config loader and task
// registry. No live SSH, Kubernetes cluster, image or remote chart is needed.
func TestRMSStratumSIMExampleDryRun(t *testing.T) {
	workspace := t.TempDir()
	source, err := os.ReadFile("../../../docs/examples/dsx/rms-stratumsim/dante.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := yaml.Unmarshal(source, &document); err != nil {
		t.Fatal(err)
	}
	global := document["global"].(map[string]any)
	global["exec_mode"] = "dry-run"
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
	// This is a syntax fixture for planning, not a claim of RMS compatibility.
	fixture := "name: dry-run-fixture\nequipment:\n  - label: compute-01\n    type: dgx-h100\n    protocols:\n      - type: Redfish\n        address: 0.0.0.0\n        port: 10000\n"
	if err := os.WriteFile(filepath.Join(workspace, "equipment.yaml"), []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	conf, err := config.LoadWorkflowConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	var results tasks.WorkflowResults
	for _, workflow := range []string{"deploy", "deploy", "destroy", "destroy"} {
		steps := conf.Workflows[workflow]
		if len(steps) != 2 {
			t.Fatalf("%s: expected two steps, got %d", workflow, len(steps))
		}
		for _, step := range steps {
			init, ok := initFuncNames[step.Name]
			if !ok {
				t.Fatalf("unregistered documented task %s", step.Name)
			}
			task, err := init(conf)
			if err != nil {
				t.Fatalf("%s init: %v", step.Name, err)
			}
			results, err = task.Run(results)
			if err != nil {
				t.Fatalf("%s run: %v", step.Name, err)
			}
		}
	}
	if results.DeployStratumSim == nil || !results.DeployStratumSim.Planned || results.DeployStratumSim.APIURL != "" {
		t.Fatal("dry run reported an observed simulator endpoint")
	}
	for _, device := range results.DeployStratumSim.Devices {
		if device.BMC != nil || device.NVOS != nil {
			t.Fatal("dry run invented management addresses")
		}
	}
	if results.DeployNicoRms == nil || results.DeployNicoRms.Validation != "dry-run" {
		t.Fatal("dry run reported validated RMS readiness")
	}
	if results.DestroyStratumSim == nil || !results.DestroyStratumSim.Planned || len(results.DestroyStratumSim.Removed) != 0 {
		t.Fatal("dry run reported actual simulator deletion")
	}
	if results.DestroyNicoRms == nil || results.DestroyNicoRms.Removed {
		t.Fatal("dry run reported actual RMS deletion")
	}
}
