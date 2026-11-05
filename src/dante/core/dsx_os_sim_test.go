// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
)

// Load the documented DSX OS simulator workspace through the real config loader, then init and dry-run every task of every
// workflow. No SSH host is needed.
func TestDsxOsSimExampleDryRun(t *testing.T) {
	conf, err := config.LoadWorkflowConfig("../../../docs/examples/dsx/dsx-os-sim/dante.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if conf.Global.BlockOnExit != "always" || conf.Global.Visualizer.Enabled == nil || !*conf.Global.Visualizer.Enabled {
		t.Fatal("the example must set global.block_on_exit: always and enable the Visualizer")
	}
	// The YAML anchor gives every task the same site settings.
	for name, site := range map[string]struct {
		workDir, registry string
		container         *bool
	}{
		"validate-dsx-site":      {conf.Tasks.ValidateDsxSite.WorkDir, conf.Tasks.ValidateDsxSite.Registry, conf.Tasks.ValidateDsxSite.HostContainer.Enabled},
		"validate-dsx-site-host": {conf.Tasks.ValidateDsxSiteHost.WorkDir, conf.Tasks.ValidateDsxSiteHost.Registry, conf.Tasks.ValidateDsxSiteHost.HostContainer.Enabled},
		"deploy-dsx-site":        {conf.Tasks.DeployDsxSite.WorkDir, conf.Tasks.DeployDsxSite.Registry, conf.Tasks.DeployDsxSite.HostContainer.Enabled},
		"destroy-dsx-site":       {conf.Tasks.DestroyDsxSite.WorkDir, conf.Tasks.DestroyDsxSite.Registry, conf.Tasks.DestroyDsxSite.HostContainer.Enabled},
	} {
		if site.workDir != "/var/lib/dsx-site" || site.registry == "" || site.container == nil || !*site.container {
			t.Errorf("%s does not have the shared site settings: %+v", name, site)
		}
	}
	if conf.Tasks.ValidateDsxSiteHost.Fix == nil || !*conf.Tasks.ValidateDsxSiteHost.Fix {
		t.Error("validate-dsx-site-host lost its own fix setting")
	}
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	var results tasks.WorkflowResults
	for _, workflow := range []string{"deploy-dsx-os-sim", "destroy-dsx-os-sim"} {
		steps := conf.Workflows[workflow]
		if len(steps) == 0 {
			t.Fatalf("workflow %s is missing or empty", workflow)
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
			if results, err = task.Run(results); err != nil {
				t.Fatalf("%s run: %v", step.Name, err)
			}
		}
	}
	if results.DeployDsxSite == nil || results.DeployDsxSite.AssetsSHA256 == "" || len(results.DeployDsxSite.Stages) != 1 ||
		results.DeployDsxSite.Stages[0] != "all" {
		t.Fatalf("unexpected deploy-dsx-site result: %+v", results.DeployDsxSite)
	}
	if results.ValidateDsxSiteHost == nil || results.ValidateDsxSite == nil || results.DestroyDsxSite == nil {
		t.Fatal("a dsx-site task did not record its result")
	}
}
