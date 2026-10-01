// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_simulator_site

import (
	"testing"

	"github.com/creasty/defaults"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	rmstypes "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_rms/types"
)

func TestSiteUsesDeployedRMSEndpointWithoutSSH(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	for _, test := range []struct {
		name, configured string
		rms              *rmstypes.Result
		wantErr          bool
	}{
		{"deployment result", "", &rmstypes.Result{Endpoint: "http://rms-api-server.factory-rms.svc.cluster.local:8801"}, false},
		{"explicit external endpoint", "https://external-rms.example:8801", nil, false},
		{"missing endpoint", "", nil, true},
		{"explicit value is not overwritten", "invalid\nendpoint", &rmstypes.Result{Endpoint: "http://rms:8801"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var conf tasks.WorkflowConfig
			conf.Tasks.PrepareNicoSimulatorSite.SiteRequest = factorytypes.SiteRequest{
				Name: "factory-core", SiteID: "a624a16d-2b90-46d3-bb5a-87ec4cda915c", SiteName: "Factory",
				CoreChart: "/charts/core", AgentChart: "/charts/agent", FlowChart: "/charts/flow",
				CoreRepository: "registry.example/core", CoreTag: "pinned",
				AgentRepository: "registry.example/agent", AgentTag: "pinned",
				FlowRepository: "registry.example/flow", FlowTag: "pinned", RMSAddress: test.configured,
			}
			if err := defaults.Set(&conf.Tasks.PrepareNicoSimulatorSite); err != nil {
				t.Fatal(err)
			}
			task, err := InitTask(conf)
			if err != nil {
				t.Fatal(err)
			}
			result, err := task.Run(tasks.WorkflowResults{DeployRms: test.rms})
			if (err != nil) != test.wantErr {
				t.Fatalf("unexpected site result: %+v, %v", result.PrepareNicoSimulatorSite, err)
			}
			if !test.wantErr && (result.PrepareNicoSimulatorSite == nil || !result.PrepareNicoSimulatorSite.Planned) {
				t.Fatal("site preparation did not return a dry-run plan")
			}
		})
	}
}

func TestSiteChartRegistryInheritanceKeepsExplicitSourcePaths(t *testing.T) {
	var conf tasks.WorkflowConfig
	conf.Global.ChartRegistry.Repository = "nvcr.io/global/team"
	conf.NGC.APIKey = "private-factory-chart-key"
	conf.Tasks.PrepareNicoSimulatorSite.ChartRegistry.Repository = "nvcr.io/task/team"
	conf.Tasks.PrepareNicoSimulatorSite.CoreChart = "/custom/core"
	conf.Tasks.PrepareNicoSimulatorSite.AgentChart = "/custom/agent"
	conf.Tasks.PrepareNicoSimulatorSite.FlowChart = "/custom/flow"
	initialized, err := InitTask(conf)
	if err != nil {
		t.Fatal(err)
	}
	c := initialized.(*Task).conf
	if c.ChartRegistry.Repository != "nvcr.io/task/team" || c.ChartRegistry.NGCAPIKey != conf.NGC.APIKey {
		t.Fatal("factory chart cache lost task override or runtime authentication")
	}
	if c.CoreChart != "/custom/core" || c.AgentChart != "/custom/agent" || c.FlowChart != "/custom/flow" {
		t.Fatal("explicit local chart selections were replaced")
	}
	if conf.Tasks.PrepareNicoSimulatorSite.ChartRegistry.NGCAPIKey != "" {
		t.Fatal("runtime authentication mutated the workflow source configuration")
	}
}
