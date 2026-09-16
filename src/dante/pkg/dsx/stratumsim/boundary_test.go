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
		"core/tasks-registry.go":                         true,
		"tasks/workflow.go":                              true,
		"tasks/dsx/prepare_nico_lab_config/lib.go":       true,
		"tasks/dsx/prepare_nico_lab_config/types/lib.go": true,
		"tasks/dsx/validate_nico/lib.go":                 true,
		"tasks/dsx/validate_nico/api.go":                 true,
		"pkg/report_visualizer/lib.go":                   true,
		"pkg/report_visualizer/stratumsim_proxy.go":      true,
		"pkg/report_visualizer/stratumsim_proxy_test.go": true,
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
			if plugin && !own && !wiring[rel] {
				t.Errorf("undocumented plugin dependency: %s imports %s", rel, dependency)
			}
			if own && (strings.Contains(dependency, "/nico_vm") || strings.Contains(dependency, "/vmctl")) {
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
