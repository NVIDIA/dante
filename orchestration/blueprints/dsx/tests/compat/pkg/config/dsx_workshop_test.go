// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkshopConfigMigration(t *testing.T) {
	for _, tc := range []struct {
		name, yaml, site string
		enabled          bool
	}{
		{"default off", "{}", "", false},
		{"new", "global:\n  dsx_workshop:\n    enabled: true\n    site_name: new-site", "new-site", true},
		{"previous global key", "global:\n  workshop:\n    enabled: true\n    site_name: previous-site", "previous-site", true},
		{"new disable wins", "global:\n  dsx_workshop:\n    enabled: false\n  workshop:\n    enabled: true\n    site_name: previous-site", "", false},
		{"legacy", "global:\n  visualizer:\n    workshop:\n      site_name: old-site", "old-site", true},
		{"explicit disable wins", "global:\n  workshop:\n    enabled: false\n  visualizer:\n    workshop:\n      site_name: old-site", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := LoadWorkflowConfigFromLiteral(tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			if c.Global.DSXWorkshop.Enabled == nil || *c.Global.DSXWorkshop.Enabled != tc.enabled || c.Global.DSXWorkshop.SiteName != tc.site {
				t.Fatalf("wrong migrated config: %+v", c.Global.DSXWorkshop)
			}
			out, err := yaml.Marshal(c.Global.Visualizer)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(out), "workshop") {
				t.Fatal("workshop leaked into visualizer config")
			}
		})
	}
}

func TestLegacyWorkshopInventoryResolvesRelativeToWorkspace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dante.yaml")
	if err := os.WriteFile(path, []byte("global:\n  visualizer:\n    workshop:\n      inventory_file: expected.json\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadWorkflowConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Global.DSXWorkshop.InventoryFile != filepath.Join(dir, "expected.json") {
		t.Fatal("lost relative fixture path during migration")
	}
}
