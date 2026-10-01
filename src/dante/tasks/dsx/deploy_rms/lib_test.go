// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_rms

import (
	"encoding/json"
	"strings"

	"github.com/creasty/defaults"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	buildtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_simulator_images/types"
	deploytypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_rms/types"
	"testing"
)

func TestDryRunPreservesNestedBuildImageAndExplicitOverrides(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	for _, explicit := range []bool{false, true} {
		insecure := true
		conf := types.Config{ChartPath: "/srv/rms/helm", Insecure: &insecure}
		if err := defaults.Set(&conf); err != nil {
			t.Fatal(err)
		}
		want := "registry.example.invalid/rms:build123"
		if explicit {
			conf.ImageRepository, conf.ImageTag = "registry.example.invalid/override", "v1.2.3"
			want = conf.ImageRepository + ":" + conf.ImageTag
		}
		input := tasks.WorkflowResults{DeployNico: &deploytypes.Result{BuildNicoSimulatorImages: &buildtypes.Result{RMSImage: "registry.example.invalid/rms:build123"}}}
		result, err := (Task{conf: conf}).Run(input)
		if err != nil {
			t.Fatal(err)
		}
		if result.DeployRms == nil || result.DeployRms.Image != want || result.DeployRms.Validation != "dry-run" || result.DeployRms.Endpoint != "http://rms-api-server.rms.svc.cluster.local:8801" {
			t.Fatalf("result=%+v", result.DeployRms)
		}
	}
}

func TestConfiguredSourceIsNotReplacedByNICoSimulatorImage(t *testing.T) {
	conf := types.Config{SourcePath: "/srv/source", Revision: "v1.2.3"}
	input := tasks.WorkflowResults{DeployNico: &deploytypes.Result{BuildNicoSimulatorImages: &buildtypes.Result{RMSImage: "registry.example.invalid/rms:build123"}}}
	req := (Task{conf: conf}).request(input)
	if req.ImageRepository != "" || req.ImageTag != "" || req.SourcePath != "/srv/source" {
		t.Fatalf("source configuration replaced: %+v", req)
	}
}

func TestChartRegistryInheritsWorkflowAndPreservesExplicitSource(t *testing.T) {
	workflow := tasks.WorkflowConfig{}
	workflow.Global.ChartRegistry = charttypes.Config{Repository: "nvcr.io/org/team", Charts: map[string]charttypes.Reference{"rack-manager": {Version: "1.1.1"}}}
	workflow.NGC.APIKey = "test-only-runtime-key"
	conf := types.Config{ChartPath: "/operator/pinned-chart.tgz", ChartRegistry: charttypes.Config{Charts: map[string]charttypes.Reference{"rack-manager": {Repository: "registry.example/custom"}}}}
	req := (Task{conf: conf, workflowConf: workflow}).request(tasks.WorkflowResults{})
	selected := req.ChartRegistry.Charts["rack-manager"]
	if req.ChartRegistry.Repository != "nvcr.io/org/team" || selected.Repository != "registry.example/custom" || selected.Version != "1.1.1" || req.ChartRegistry.NGCAPIKey != workflow.NGC.APIKey {
		t.Fatal("task chart overrides did not inherit workflow defaults and runtime authentication")
	}
	if len(req.ChartRegistry.SkipReferences) != 1 || req.ChartRegistry.SkipReferences[0] != conf.ChartPath {
		t.Fatal("explicit chart path did not preserve the caller's source")
	}
	serialized, err := json.Marshal(req.ChartRegistry)
	if err != nil || strings.Contains(string(serialized), workflow.NGC.APIKey) {
		t.Fatal("runtime chart credential was serialized")
	}
	enabled := false
	conf.ChartRegistry.Enabled = &enabled
	if (Task{conf: conf, workflowConf: workflow}).request(tasks.WorkflowResults{}).ChartRegistry.IsEnabled() {
		t.Fatal("task opt-out was replaced by global enablement")
	}
}
