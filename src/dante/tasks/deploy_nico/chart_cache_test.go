// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico

import (
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	"testing"
)

func TestChartRegistryInheritancePreservesStageOverrideAndSecret(t *testing.T) {
	c := workflowConfig(types.Config{ClusterBackend: types.ClusterBackendMicroK8s, VMLifecycle: boolPtr(false)}, nil)
	c.Global.ChartRegistry = charttypes.Config{Repository: "nvcr.io/global/team", Charts: map[string]charttypes.Reference{"nico": {Version: "0.1.1"}}}
	c.NGC.APIKey = "private-chart-test-key"
	c.Tasks.DeployNico.ChartRegistry.Repository = "nvcr.io/task/team"
	c.Tasks.DeployNico.PrepareNicoLabConfig.ChartRegistry.Charts = map[string]charttypes.Reference{"nico": {Repository: "nvcr.io/override/team"}}
	c.Tasks.DeployNico.PrepareNicoDpf.ChartRegistry.Enabled = boolPtr(false)
	initialized, err := InitTask(c)
	if err != nil {
		t.Fatal(err)
	}
	conf := initialized.(*Task).conf
	for name, config := range map[string]charttypes.Config{"build": conf.BuildNicoImages.ChartRegistry, "lab": conf.PrepareNicoLabConfig.ChartRegistry, "prerequisites": conf.DeployNicoPrerequisites.ChartRegistry, "dpf": conf.PrepareNicoDpf.ChartRegistry, "core": conf.DeployNicoCore.ChartRegistry, "rest": conf.DeployNicoRest.ChartRegistry, "flow": conf.DeployNicoFlow.ChartRegistry, "site-agent": conf.DeployNicoSiteAgent.ChartRegistry} {
		if config.Repository != "nvcr.io/task/team" || config.NGCAPIKey != c.NGC.APIKey {
			t.Fatalf("%s lost task base or runtime key", name)
		}
	}
	selected, version, err := conf.PrepareNicoLabConfig.ChartRegistry.Resolve("nico", "0.0.1")
	if err != nil || selected != "oci://nvcr.io/override/team/nico" || version != "0.1.1" {
		t.Fatalf("per-chart override failed: %s %s %v", selected, version, err)
	}
	if conf.PrepareNicoDpf.ChartRegistry.IsEnabled() {
		t.Fatal("explicit stage opt-out was ignored")
	}
	if c.Global.ChartRegistry.Charts["nico"].Repository != "" || c.Tasks.DeployNico.PrepareNicoLabConfig.ChartRegistry.Charts["nico"].Version != "" {
		t.Fatal("inheritance mutated input chart overrides")
	}
}
