// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package connect_nico_simulator_fleet

import (
	"testing"

	"github.com/creasty/defaults"
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	rmstypes "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_rms/types"
)

func TestFleetUsesCanonicalRMSResultWithoutSSH(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	for _, test := range []struct {
		name               string
		namespace, release string
		rms                *rmstypes.Result
		wantErr            bool
	}{
		{"deployment result", "", "", &rmstypes.Result{Namespace: "factory-rms", Release: "factory-rms"}, false},
		{"explicit release wins", "factory-rms", "factory-rms", &rmstypes.Result{Namespace: "nico-system", Release: "invalid release"}, false},
		{"missing release", "", "", nil, true},
		{"protected namespace", "", "", &rmstypes.Result{Namespace: "nico-system", Release: "rms"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var conf tasks.WorkflowConfig
			conf.Tasks.ConnectNicoSimulatorFleet.Request = factorytypes.Request{
				RMSNamespace: test.namespace, RMSRelease: test.release,
				Namespace: "factory-core", CoreDeployment: "factory-api", CoreService: "factory-api",
				CoreCASecret: "factory-cert", CoreConfigMap: "factory-config", SiteAgentConfigMap: "factory-agent",
				SiteID: "a624a16d-2b90-46d3-bb5a-87ec4cda915c", NetworkImage: "registry.example/network:pinned", ScoutImage: "registry.example/scout:pinned",
			}
			if err := defaults.Set(&conf.Tasks.ConnectNicoSimulatorFleet); err != nil {
				t.Fatal(err)
			}
			task, err := InitTask(conf)
			if err != nil {
				t.Fatal(err)
			}
			result, err := task.Run(tasks.WorkflowResults{
				DeployRms:        test.rms,
				DeployStratumSim: &stratumsim.Result{Namespace: "factory-hardware", Name: "hardware", EndpointMode: "pod-ports", Devices: []stratumsim.Device{{Label: "compute-01"}}},
			})
			if (err != nil) != test.wantErr {
				t.Fatalf("unexpected fleet result: %+v, %v", result.ConnectNicoSimulatorFleet, err)
			}
			if !test.wantErr && (result.ConnectNicoSimulatorFleet == nil || !result.ConnectNicoSimulatorFleet.Planned || result.ConnectNicoSimulatorFleet.ReadyVerified) {
				t.Fatal("fleet connection did not return a dry-run plan")
			}
		})
	}
}
