// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import "testing"

func TestNicoSourceBuildStagesDefaultDisabledAndLoadInlineOptions(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		source := "tasks: {deploy-nico: {}}"
		if enabled {
			source = `tasks:
  deploy-nico:
    build-nico-vm-images: {enabled: true, local: false, registry_insecure: true}
    build-nico-vm-runtime: {enabled: true, local: false}
    deploy-rms: {enabled: true, namespace: rack-manager}
    deploy-stratum-sim: {enabled: true, endpoint_mode: pod-ports}
`
		}
		conf, err := LoadWorkflowConfigFromLiteral(source)
		if err != nil {
			t.Fatal(err)
		}
		nico := conf.Tasks.DeployNico
		for _, flag := range []*bool{nico.BuildNicoVmImages.Enabled, nico.BuildNicoVmRuntime.Enabled, nico.DeployRms.Enabled, nico.DeployStratumSim.Enabled} {
			if flag == nil || *flag != enabled {
				t.Fatal("optional stage default or opt-in was lost")
			}
		}
		if enabled && (*nico.BuildNicoVmImages.Local || !*nico.BuildNicoVmImages.RegistryInsecure || *nico.BuildNicoVmRuntime.Local || nico.DeployRms.Namespace != "rack-manager" || nico.DeployStratumSim.EndpointMode != "pod-ports") {
			t.Fatal("inline stage settings were lost")
		}
	}
}
