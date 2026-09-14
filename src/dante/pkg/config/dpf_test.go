// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestDPFNestedConfigurationAndLegacyAliases(t *testing.T) {
	for _, settings := range []string{
		`tasks:
  build-nico-images:
    dpf: {enabled: true, chart_version: "0.2.0", build_version: "v0.2.0"}
  prepare-nico-lab-config:
    dpf: {enabled: true, service_registry: "registry.example/nico"}
  deploy-nico-prerequisites:
    dpf: {enabled: true, dpu_interface: eno1, dpu_cluster_vip: "192.0.2.10"}
  exercise-nico-machine-flow:
    dpf: {enabled: true}
`,
		`tasks:
  build-nico-images:
    dpf_enabled: true
    dpf_chart_version: "0.2.0"
    dpf_build_version: "v0.2.0"
  prepare-nico-lab-config:
    dpf_enabled: true
    dpf_service_registry: "registry.example/nico"
  deploy-nico-prerequisites:
    dpf_enabled: true
    dpf_dpu_interface: eno1
    dpf_dpu_cluster_vip: "192.0.2.10"
  exercise-nico-machine-flow:
    dpf_enabled: true
`,
	} {
		conf, err := LoadWorkflowConfigFromLiteral(settings)
		if err != nil {
			t.Fatal(err)
		}
		build := conf.Tasks.BuildNicoImages.DPF
		if build.Enabled == nil || !*build.Enabled || build.ChartVersion != "0.2.0" || build.BuildVersion != "v0.2.0" {
			t.Fatalf("build options were lost: %+v", build)
		}
		lab := conf.Tasks.PrepareNicoLabConfig.DPF
		if lab.Enabled == nil || !*lab.Enabled || lab.ServiceRegistry != "registry.example/nico" {
			t.Fatalf("lab options were lost: %+v", lab)
		}
		prereqs := conf.Tasks.DeployNicoPrerequisites.DPF
		if prereqs.Enabled == nil || !*prereqs.Enabled || prereqs.DPUInterface != "eno1" || prereqs.DPUClusterVIP != "192.0.2.10" {
			t.Fatalf("prerequisite options were lost: %+v", prereqs)
		}
		if !*conf.Tasks.ExerciseNicoMachineFlow.DPF.Enabled {
			t.Fatal("registration did not enable DPF")
		}
		rendered, err := yaml.Marshal(conf.Tasks.BuildNicoImages)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(rendered), "dpf_enabled:") || !strings.Contains(string(rendered), "dpf:") {
			t.Fatalf("configuration did not normalize to dpf: %s", rendered)
		}
	}
}

func TestDPFConfigurationDefaultsAndConflicts(t *testing.T) {
	conf, err := LoadWorkflowConfigFromLiteral("{}")
	if err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []*bool{conf.Tasks.BuildNicoImages.DPF.Enabled, conf.Tasks.PrepareNicoLabConfig.DPF.Enabled, conf.Tasks.DeployNicoPrerequisites.DPF.Enabled, conf.Tasks.ExerciseNicoMachineFlow.DPF.Enabled} {
		if enabled == nil || *enabled {
			t.Fatal("DPF must default to disabled")
		}
	}
	for _, task := range []string{"build-nico-images", "prepare-nico-lab-config", "deploy-nico-prerequisites", "exercise-nico-machine-flow"} {
		_, err := LoadWorkflowConfigFromLiteral("tasks:\n  " + task + ":\n    dpf_enabled: true\n    dpf:\n      enabled: false\n")
		if err == nil || !strings.Contains(err.Error(), "configure dpf.enabled only once") {
			t.Fatalf("conflicting %s flags: %v", task, err)
		}
	}
}
