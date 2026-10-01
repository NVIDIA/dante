// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	"gopkg.in/yaml.v3"
)

func TestChartRegistryWorkflowOptOutSurvivesDefaults(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "dante.yaml")
	if err := os.WriteFile(path, []byte(`global:
  chart_registry:
    repository: oci://nvcr.io/org/team
    enabled: false
tasks:
  deploy-kamaji: {}
  deploy-cnpg-operator:
    chart_registry:
      enabled: true
workflows: {}
`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadWorkflowConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	inherited := cfg.Tasks.DeployKamaji.ChartRegistry.WithDefaults(cfg.ChartRegistryDefaults())
	if inherited.IsEnabled() {
		t.Fatal("loaded task default shadows workflow enabled:false")
	}
	explicit := cfg.Tasks.DeployCnpgOperator.ChartRegistry.WithDefaults(cfg.ChartRegistryDefaults())
	if !explicit.IsEnabled() {
		t.Fatal("explicit task opt-in lost")
	}
}

func TestChartRegistryLoadedDefaultsAndInvocationInheritance(t *testing.T) {
	cfg, err := LoadWorkflowConfigFromLiteral(`global:
  chart_registry:
    repository: oci://nvcr.io/org/team
    enabled: false
    charts:
      nico: {enabled: false, version: "1.2.3"}
tasks:
  deploy-kamaji:
    chart_registry:
      charts:
        nico: {path: alternate/nico}
  deploy-cnpg-operator:
    chart_registry: {enabled: true}
  deploy-nico:
    chart_registry: {enabled: false}
    prepare-nico-lab-config:
      chart_registry: {repository: oci://registry.example/charts}
    prepare-nico-dpf:
      chart_registry: {enabled: true}
workflows:
  checks:
    - name: deploy-kamaji
      config:
        chart_registry: {enabled: true}
    - name: deploy-cnpg-operator
      config:
        chart_registry: {enabled: false}
    - name: deploy-kamaji
      config:
        chart_registry: {repository: oci://registry.example/charts}
`)
	if err != nil {
		t.Fatal(err)
	}
	if nils := collectNilPaths(reflect.ValueOf(cfg.Global.ChartRegistry), "global.chart_registry", map[uintptr]struct{}{}); len(nils) != 0 {
		t.Fatalf("loaded chart map has nil values: %v", nils)
	}
	if nils := collectNilPaths(reflect.ValueOf(cfg.Tasks.DeployKamaji.ChartRegistry), "task.chart_registry", map[uintptr]struct{}{}); len(nils) != 0 {
		t.Fatalf("loaded task chart map has nil values: %v", nils)
	}
	for i, want := range []bool{true, false, false} {
		selected, err := cfg.WithTaskInvocationConfig(cfg.Workflows["checks"][i])
		if err != nil {
			t.Fatal(err)
		}
		registry := selected.Tasks.DeployKamaji.ChartRegistry
		if i == 1 {
			registry = selected.Tasks.DeployCnpgOperator.ChartRegistry
		}
		registry = registry.WithDefaults(selected.ChartRegistryDefaults())
		if registry.IsEnabled() != want {
			t.Fatalf("invocation %d enablement = %v, want %v", i, registry.IsEnabled(), want)
		}
		if i == 0 && *registry.Charts["nico"].Enabled {
			t.Fatal("task chart path override lost global per-chart opt-out")
		}
	}
	if !*cfg.Tasks.DeployKamaji.ChartRegistry.EnabledInherited || !cfg.Tasks.DeployCnpgOperator.ChartRegistry.WithDefaults(cfg.ChartRegistryDefaults()).IsEnabled() {
		t.Fatal("invocation mutated the original task choices")
	}
	parent := cfg.Tasks.DeployNico.ChartRegistry.WithDefaults(charttypes.Config{Repository: "oci://nvcr.io/org/team", Enabled: chartBool(true)})
	if cfg.Tasks.DeployNico.PrepareNicoLabConfig.ChartRegistry.WithDefaults(parent).IsEnabled() {
		t.Fatal("initialized stage default overrode parent opt-out")
	}
	if !cfg.Tasks.DeployNico.PrepareNicoDpf.ChartRegistry.WithDefaults(parent).IsEnabled() {
		t.Fatal("explicit stage opt-in was lost")
	}
}

func TestChartRegistryEnvironmentChoicesAreExplicit(t *testing.T) {
	for _, value := range []string{"true", "false"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("DANTE_TASKS_DEPLOYKAMAJI_CHARTREGISTRY_ENABLED", value)
			cfg, err := LoadWorkflowConfigFromLiteral(`global:
  chart_registry: {repository: oci://nvcr.io/org/team, enabled: false}
tasks:
  deploy-kamaji: {}
`)
			if err != nil {
				t.Fatal(err)
			}
			registry := cfg.Tasks.DeployKamaji.ChartRegistry.WithDefaults(cfg.ChartRegistryDefaults())
			if registry.IsEnabled() != (value == "true") || *registry.EnabledInherited {
				t.Fatalf("environment choice %q was not explicit", value)
			}
		})
	}
}

func TestChartRegistryRenderedDefaultsPreserveInheritanceAndHideRuntimeFields(t *testing.T) {
	cfg, err := LoadWorkflowConfigFromLiteral(`global:
  chart_registry:
    repository: oci://nvcr.io/org/team
    enabled: false
    charts:
      vault: {enabled: false, version: "0.25.0"}
tasks:
  deploy-kamaji:
    chart_registry:
      charts:
        vault: {version: "0.26.0"}
`)
	if err != nil {
		t.Fatal(err)
	}
	registry := cfg.Tasks.DeployKamaji.ChartRegistry
	registry.NGCAPIKey = "synthetic-chart-test-key"
	registry.SourceCredentials = map[string]string{"https://helm.ngc.nvidia.com/org/team": "synthetic-source-test-key"}
	rendered, err := yaml.Marshal(map[string]any{
		"global": map[string]any{"chart_registry": cfg.Global.ChartRegistry},
		"tasks":  map[string]any{"deploy-kamaji": map[string]any{"chart_registry": registry}},
	})
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadWorkflowConfigFromLiteral(string(rendered))
	if err != nil {
		t.Fatal(err)
	}
	resolved := reloaded.Tasks.DeployKamaji.ChartRegistry.WithDefaults(reloaded.ChartRegistryDefaults())
	if resolved.IsEnabled() || *resolved.Charts["vault"].Enabled {
		t.Fatal("rendered defaults became explicit enablement")
	}
	jsonBytes, err := json.Marshal(registry.WithDefaults(cfg.ChartRegistryDefaults()))
	if err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{string(rendered), string(jsonBytes)} {
		for _, hidden := range []string{"EnabledInherited", "enabled_inherited", "synthetic-chart-test-key", "synthetic-source-test-key"} {
			if strings.Contains(output, hidden) {
				t.Fatalf("runtime field %q serialized", hidden)
			}
		}
	}
	if !strings.Contains(string(jsonBytes), `"enabled":false`) {
		t.Fatal("Helm helper JSON lost effective opt-out")
	}
}

func chartBool(value bool) *bool { return &value }

func TestChartRegistryInvocationPreservesPerChartSelections(t *testing.T) {
	cfg, err := LoadWorkflowConfigFromLiteral(`global:
  chart_registry:
    repository: oci://nvcr.io/org/team
    charts:
      vault: {enabled: true}
tasks:
  deploy-kamaji:
    chart_registry:
      charts:
        vault: {enabled: false, version: "0.25.0", repository: oci://registry.example/charts}
workflows:
  checks:
    - name: deploy-kamaji
      config:
        chart_registry:
          charts:
            vault: {version: "0.26.0"}
    - name: deploy-kamaji
      config:
        chart_registry:
          charts:
            vault: {enabled: true}
`)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{false, true} {
		invocation, err := cfg.WithTaskInvocationConfig(cfg.Workflows["checks"][i])
		if err != nil {
			t.Fatal(err)
		}
		registry := invocation.Tasks.DeployKamaji.ChartRegistry.WithDefaults(invocation.ChartRegistryDefaults())
		ref := registry.Charts["vault"]
		if *ref.Enabled != want || *ref.EnabledInherited || ref.Repository != "oci://registry.example/charts" {
			t.Fatalf("invocation %d lost per-chart selections", i)
		}
		wantVersion := "0.26.0"
		if i == 1 {
			wantVersion = "0.25.0"
		}
		if ref.Version != wantVersion {
			t.Fatalf("invocation %d version %q, want %q", i, ref.Version, wantVersion)
		}
	}
	if *cfg.Tasks.DeployKamaji.ChartRegistry.Charts["vault"].Enabled || cfg.Tasks.DeployKamaji.ChartRegistry.Charts["vault"].Version != "0.25.0" {
		t.Fatal("per-chart invocation mutated the original task")
	}
}
