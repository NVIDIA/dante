// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestDPFNestedConfiguration(t *testing.T) {
	settings := `tasks:
  deploy-nico:
    build-nico-images:
      dpf: {enabled: true, chart_version: "0.2.0", build_version: "v0.2.0"}
    prepare-nico-lab-config:
      dpf: {enabled: true, service_registry: "registry.example/nico"}
    deploy-nico-prerequisites:
      dpf: {enabled: true, dpu_interface: eno1, dpu_cluster_vip: "192.0.2.10"}
    exercise-nico-machine-flow:
      dpf: {enabled: true}
`
	conf, err := LoadWorkflowConfigFromLiteral(settings)
	if err != nil {
		t.Fatal(err)
	}
	build := conf.Tasks.DeployNico.BuildNicoImages.DPF
	if build.Enabled == nil || !*build.Enabled || build.ChartVersion != "0.2.0" || build.BuildVersion != "v0.2.0" {
		t.Fatalf("build options were lost: %+v", build)
	}
	lab := conf.Tasks.DeployNico.PrepareNicoLabConfig.DPF
	if lab.Enabled == nil || !*lab.Enabled || lab.ServiceRegistry != "registry.example/nico" {
		t.Fatalf("lab options were lost: %+v", lab)
	}
	prereqs := conf.Tasks.DeployNico.DeployNicoPrerequisites.DPF
	if prereqs.Enabled == nil || !*prereqs.Enabled || prereqs.DPUInterface != "eno1" || prereqs.DPUClusterVIP != "192.0.2.10" {
		t.Fatalf("prerequisite options were lost: %+v", prereqs)
	}
	if !*conf.Tasks.DeployNico.ExerciseNicoMachineFlow.DPF.Enabled {
		t.Fatal("registration did not enable DPF")
	}
	rendered, err := yaml.Marshal(conf.Tasks.DeployNico.BuildNicoImages)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rendered), "dpf:") {
		t.Fatalf("configuration did not retain dpf mapping: %s", rendered)
	}
}

func TestDPFConfigurationDefaults(t *testing.T) {
	conf, err := LoadWorkflowConfigFromLiteral("{}")
	if err != nil {
		t.Fatal(err)
	}
	deployNico := conf.Tasks.DeployNico
	for _, enabled := range []*bool{deployNico.BuildNicoImages.DPF.Enabled, deployNico.PrepareNicoLabConfig.DPF.Enabled, deployNico.DeployNicoPrerequisites.DPF.Enabled, deployNico.ExerciseNicoMachineFlow.DPF.Enabled} {
		if enabled == nil || !*enabled {
			t.Fatal("DPF must default to enabled")
		}
	}
}
