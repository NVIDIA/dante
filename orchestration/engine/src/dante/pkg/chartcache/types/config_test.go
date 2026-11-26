// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import (
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestSelectionInheritanceAndOptOut(t *testing.T) {
	off, on := false, true
	global := Config{Repository: "oci://nvcr.io/org/team", Enabled: &off, NGCAPIKey: "synthetic-test-key", Charts: map[string]Reference{
		"sample": {Version: "1.2.3", Repository: "oci://registry.example/charts"},
	}}
	inherited := (Config{}).WithDefaults(global)
	if inherited.IsEnabled() {
		t.Fatal("unset task setting overrides workflow opt-out")
	}
	selected := (Config{Enabled: &on, Charts: map[string]Reference{"sample": {Version: "2.0.0"}}}).WithDefaults(global)
	ref, version, err := selected.Resolve("sample", "0.1.0")
	if err != nil || ref != "oci://registry.example/charts/sample" || version != "2.0.0" {
		t.Fatalf("selection: %s %s %v", ref, version, err)
	}
	selected.Charts["sample"] = Reference{Enabled: &off}
	ref, _, err = selected.Resolve("sample", "0.1.0")
	if err != nil || ref != "" {
		t.Fatal("per-chart opt-out did not bypass cache")
	}
	if global.Charts["sample"].Version != "1.2.3" {
		t.Fatal("task config mutated global map")
	}
	raw, err := json.Marshal(selected)
	if err != nil || strings.Contains(string(raw), global.NGCAPIKey) {
		t.Fatal("credential serialized")
	}
}

func TestDecodedEnabledOverrideDoesNotMutateParent(t *testing.T) {
	global := Config{Repository: "oci://nvcr.io/org/team", Enabled: new(bool)}
	selected := (Config{}).WithDefaults(global)
	if err := yaml.Unmarshal([]byte("enabled: true\n"), &selected); err != nil {
		t.Fatal(err)
	}
	if *global.Enabled || !selected.IsEnabled() || *selected.EnabledInherited {
		t.Fatal("decoding an explicit choice changed parent enablement")
	}
}

func TestYAMLMergeMarksEnablementExplicit(t *testing.T) {
	selected := Config{Repository: "oci://nvcr.io/org/team"}
	selected.InitializeDefaults()
	if err := yaml.Unmarshal([]byte("defaults: &defaults {enabled: false}\n<<: *defaults\n"), &selected); err != nil {
		t.Fatal(err)
	}
	if selected.IsEnabled() || *selected.EnabledInherited {
		t.Fatal("YAML merge opt-out treated as an inherited default")
	}
}

func TestValidateRegistryBoundaries(t *testing.T) {
	for _, repo := range []string{"https://registry.example/charts", "nvcr.io/org/team/prefix", "registry.example/charts;command", "user:secret@registry.example/charts"} {
		if err := (Config{Repository: repo}).Validate(); err == nil {
			t.Errorf("accepted invalid repository %q", repo)
		}
	}
	cfg := Config{Repository: "nvcr.io/org/team"}
	ref, version, err := cfg.Resolve("sample", "")
	if err != nil || ref != "oci://nvcr.io/org/team/sample" || version != "0.0.1" {
		t.Fatalf("fallback version: %s %s %v", ref, version, err)
	}
	for _, version := range []string{"v26.4.0", "1.2.3-rc.1+source.abc"} {
		if _, _, err := cfg.Resolve("sample", version); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := cfg.Resolve("../sample", "1.0.0"); err == nil {
		t.Fatal("accepted traversing chart path")
	}
}
