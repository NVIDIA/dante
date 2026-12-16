// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Changes to this allowlist require updating README.md's removal checklist.
// The shared NICo/lab/VM clients are deliberately not composition roots.
func TestPluginDependencyBoundary(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	wiring := map[string]bool{
		// Devlab uses the selected deployment for initialization and the workshop topology view.
		"pkg/dsx/devlab/types/chassis.go":                                      true,
		"pkg/dsx/nico_factory/device_endpoints.go":                             true,
		"pkg/report_visualizer/workshop_rack_topology.go":                      true,
		"cmd/dsx-scout/simulator.go":                                           true,
		"pkg/report_visualizer/blueprint_dsx_handlers.go":                      true,
		"scripts/prepare_rms_stratumsim/main.go":                               true,
		"tasks/dsx/deploy_stratum_sim/lib.go":                                  true,
		"tasks/dsx/deploy_stratum_sim/types/lib.go":                            true,
		"tasks/dsx/destroy_stratum_sim/lib.go":                                 true,
		"tasks/dsx/destroy_stratum_sim/types/lib.go":                           true,
		"core/tasks-registry.go":                                               true,
		"tasks/workflow.go":                                                    true,
		"tasks/deploy_nico/stages/config/prepare_nico_lab_config/lib.go":       true,
		"tasks/deploy_nico/stages/config/prepare_nico_lab_config/types/lib.go": true,
		"tasks/deploy_nico/stages/simulator/deploy_stratum_sim/lib.go":         true,
		"tasks/deploy_nico/stages/validate/validate_nico/lib.go":               true,
		"tasks/deploy_nico/stages/validate/validate_nico/api.go":               true,
		"pkg/report_visualizer/lib.go":                                         true,
		"pkg/report_visualizer/stratumsim_proxy.go":                            true,
		"pkg/report_visualizer/stratumsim_proxy_test.go":                       true,
		// nico_factory predates this integration and owns a separate,
		// simulator-aware managed-host factory; not part of the removable plugin.
		"pkg/dsx/nico_factory/expected_wait.go":            true,
		"pkg/dsx/nico_factory/go_scout.go":                 true,
		"pkg/dsx/nico_factory/go_scout_test.go":            true,
		"pkg/dsx/nico_factory/factory_credentials_test.go": true,
		"pkg/dsx/nico_factory/chassis_test.go":             true,
		"pkg/dsx/nico_factory/nvos_test.go":                true,
		"pkg/dsx/nico_factory/source_identity_test.go":     true,
		"pkg/dsx/nico_factory/workshop_test.go":            true,
		"pkg/dsx/nico_factory/factory_test.go":             true,
		"pkg/dsx/nico_factory/inventory.go":                true,
		"pkg/dsx/nico_factory/plan.go":                     true,
		"pkg/dsx/nico_factory/scout.go":                    true,
		"pkg/dsx/nico_factory/types.go":                    true,

		"tasks/dsx/deploy_devlab/stages/fleet_test.go": true,
	}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		own := strings.HasPrefix(rel, "pkg/dsx/stratumsim/") || strings.HasPrefix(rel, "tasks/dsx/stratumsim/")
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range parsed.Imports {
			dependency, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			plugin := strings.Contains(dependency, "/dsx/stratumsim")
			// Static rack consumers share the local equipment schema. Keep the
			// runtime client outside these imports.
			const prefix = "github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/"
			staticSchema := false
			switch rel {
			case "tasks/dsx/deploy_devlab/lib.go", "tasks/dsx/deploy_devlab/rack_test.go":
				staticSchema = dependency == prefix+"api"
			case "pkg/dsx/nico_factory/authored_inventory.go":
				staticSchema = dependency == prefix+"api" || dependency == prefix+"types"
			case "pkg/dsx/nico_factory/types/inventory.go", "tasks/dsx/deploy_devlab/stages/fleet.go":
				staticSchema = dependency == prefix+"types"
			}
			if plugin && !own && !wiring[rel] && !staticSchema {
				t.Errorf("undocumented plugin dependency: %s imports %s", rel, dependency)
			}
			simulatorOnly := own || strings.HasPrefix(rel, "pkg/dsx/devlab/") || strings.HasPrefix(rel, "tasks/dsx/deploy_devlab/") || strings.HasPrefix(rel, "pkg/dsx/nico_factory/")
			if simulatorOnly && (strings.Contains(dependency, "/nico_vm") || strings.Contains(dependency, "/vmctl")) {
				t.Errorf("plugin must not own VM lifecycle: %s imports %s", rel, dependency)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSharedClientsContainNoSimulatorState(t *testing.T) {
	for _, directory := range []string{"../nico", "../nico_lab"} {
		entries, err := filepath.Glob(filepath.Join(directory, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range entries {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(parsed, func(node ast.Node) bool {
				if name, ok := node.(*ast.Ident); ok && strings.Contains(strings.ToLower(name.Name), "stratumsim") {
					t.Errorf("simulator-owned identifier remains in shared client: %s: %s", path, name.Name)
				}
				return true
			})
		}
	}
}
