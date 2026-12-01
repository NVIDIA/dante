// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stages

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
			conf.Tasks.DeployMirage.Site.SiteRequest = factorytypes.SiteRequest{
				Name: "factory-core", SiteID: "a624a16d-2b90-46d3-bb5a-87ec4cda915c", SiteName: "Factory",
				CoreChart: "/charts/core", AgentChart: "/charts/agent", FlowChart: "/charts/flow",
				CoreRepository: "registry.example/core", CoreTag: "pinned",
				AgentRepository: "registry.example/agent", AgentTag: "pinned",
				FlowRepository: "registry.example/flow", FlowTag: "pinned", RMSAddress: test.configured,
			}
			if err := defaults.Set(&conf.Tasks.DeployMirage.Site); err != nil {
				t.Fatal(err)
			}
			task := NewSite(conf.Tasks.DeployMirage.Site, conf)
			result, err := task.Prepare(tasks.WorkflowResults{DeployRms: test.rms})
			if (err != nil) != test.wantErr {
				t.Fatalf("unexpected site result: %+v, %v", result, err)
			}
			if !test.wantErr && (result == nil || !result.Planned) {
				t.Fatal("site preparation did not return a dry-run plan")
			}
		})
	}
}

func TestSiteChartRegistryInheritanceKeepsExplicitSourcePaths(t *testing.T) {
	var conf tasks.WorkflowConfig
	conf.Global.ChartRegistry.Repository = "nvcr.io/global/team"
	conf.NGC.APIKey = "private-factory-chart-key"
	conf.Tasks.DeployMirage.Site.ChartRegistry.Repository = "nvcr.io/task/team"
	conf.Tasks.DeployMirage.Site.CoreChart = "/custom/core"
	conf.Tasks.DeployMirage.Site.AgentChart = "/custom/agent"
	conf.Tasks.DeployMirage.Site.FlowChart = "/custom/flow"
	c := NewSite(conf.Tasks.DeployMirage.Site, conf).conf
	if c.ChartRegistry.Repository != "nvcr.io/task/team" || c.ChartRegistry.NGCAPIKey != conf.NGC.APIKey {
		t.Fatal("factory chart cache lost task override or runtime authentication")
	}
	if c.CoreChart != "/custom/core" || c.AgentChart != "/custom/agent" || c.FlowChart != "/custom/flow" {
		t.Fatal("explicit local chart selections were replaced")
	}
	if conf.Tasks.DeployMirage.Site.ChartRegistry.NGCAPIKey != "" {
		t.Fatal("runtime authentication mutated the workflow source configuration")
	}
}
