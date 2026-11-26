// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_gpu_operator

import (
	"testing"

	"gopkg.in/yaml.v3"
	"gotest.tools/v3/assert"
)

func TestResolveMIGPoolLayoutSingle(t *testing.T) {
	res, err := resolveMIGPoolLayout("single", []string{"2g.48gb+gfx"})
	assert.NilError(t, err)
	assert.Assert(t, res.UseCustomConfig)
	assert.Assert(t, res.LabelKey != "")
	assert.Assert(t, res.Geometry != "")
}

func TestResolveMIGPoolLayoutMixed(t *testing.T) {
	res, err := resolveMIGPoolLayout("mixed", []string{"v1.16G", "v1.16G", "v2.32G"})
	assert.NilError(t, err)
	assert.Assert(t, res.UseCustomConfig)
	assert.Equal(t, 2, len(res.MixedDevices))
	assert.Equal(t, 2, res.MixedDevices["1g.16gb"])
	assert.Equal(t, 1, res.MixedDevices["2g.32gb"])
}

func TestResolveEKSClusterMigStrategy(t *testing.T) {
	cases := []struct {
		mode     string
		anyMixed bool
		want     string
		wantErr  bool
	}{
		{"", false, "single", false},
		{"auto", false, "single", false},
		{"", true, "mixed", false},
		{"auto", true, "mixed", false},
		{"single", false, "single", false},
		{"single", true, "", true},
		{"mixed", false, "mixed", false},
		{"mixed", true, "mixed", false},
	}
	for _, c := range cases {
		got, err := resolveEKSClusterMigStrategy(c.mode, c.anyMixed)
		if c.wantErr {
			const wantErrText = "cluster_mig_strategy single is incompatible with a node pool of type: mixed; use auto or mixed, or remove mixed pools from this cluster"
			assert.Error(t, err, wantErrText)
			continue
		}
		assert.NilError(t, err)
		assert.Equal(t, c.want, got)
	}
}

func TestBuildCombinedCustomMIGYAML(t *testing.T) {
	resolved := map[string]eksMIGProfileResolution{
		"a": {LabelKey: "all-foo", UseCustomConfig: true, Geometry: "1g.10gb"},
		"b": {
			LabelKey:        "all-bar",
			UseCustomConfig: true,
			MixedDevices:    map[string]int{"1g.10gb": 2},
		},
	}
	y := buildCombinedCustomMIGYAML(resolved)
	assert.Assert(t, y != "")

	var doc struct {
		Version    string `yaml:"version"`
		MigConfigs map[string][]struct {
			Devices    string         `yaml:"devices"`
			MigEnabled bool           `yaml:"mig-enabled"`
			MigDevices map[string]int `yaml:"mig-devices"`
		} `yaml:"mig-configs"`
	}
	err := yaml.Unmarshal([]byte(y), &doc)
	assert.NilError(t, err)
	assert.Equal(t, "v1", doc.Version)

	_, hasDisabled := doc.MigConfigs["all-disabled"]
	_, hasFoo := doc.MigConfigs["all-foo"]
	_, hasBar := doc.MigConfigs["all-bar"]
	assert.Assert(t, hasDisabled && hasFoo && hasBar)

	assert.Equal(t, 1, len(doc.MigConfigs["all-disabled"]))
	assert.Equal(t, false, doc.MigConfigs["all-disabled"][0].MigEnabled)
	assert.Equal(t, 0, len(doc.MigConfigs["all-disabled"][0].MigDevices))

	assert.Equal(t, 1, len(doc.MigConfigs["all-foo"]))
	foo := doc.MigConfigs["all-foo"][0]
	assert.Equal(t, true, foo.MigEnabled)
	assert.Equal(t, "all", foo.Devices)
	assert.DeepEqual(t, resolved["a"].deviceCounts(), foo.MigDevices)

	assert.Equal(t, 1, len(doc.MigConfigs["all-bar"]))
	bar := doc.MigConfigs["all-bar"][0]
	assert.Equal(t, true, bar.MigEnabled)
	assert.Equal(t, "all", bar.Devices)
	assert.DeepEqual(t, resolved["b"].deviceCounts(), bar.MigDevices)
}
