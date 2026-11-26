// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
)

var examplePlaceholder = regexp.MustCompile(`REPLACE_WITH_[A-Z0-9_]*`)

// filledExample returns the example with its REPLACE_WITH_ placeholders filled with well-formed test values.
func filledExample(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	filled := examplePlaceholder.ReplaceAllStringFunc(string(data), func(p string) string {
		switch {
		case p == "REPLACE_WITH_SHA256" || p == "REPLACE_WITH_DIGEST":
			return strings.Repeat("0", 64)
		case strings.Contains(p, "40_CHARACTER"):
			return strings.Repeat("0", 40)
		default:
			return "test" + strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(p, "REPLACE_WITH_"), "_", ""))
		}
	})
	out := filepath.Join(t.TempDir(), "dante.yaml")
	if err := os.WriteFile(out, []byte(filled), 0o600); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestDsxOsSimNcpdkExampleStepsInit initializes every step of the dsx-os-sim-ncpdk
// example's workflows with its step config, as a run does before any host work.
// Steps that override task settings through workflow step config can leave a
// combination that InitTask rejects; this test finds it without a host.
func TestDsxOsSimNcpdkExampleStepsInit(t *testing.T) {
	conf, err := config.LoadWorkflowConfig(filledExample(t, "../../../docs/examples/dsx/dsx-os-sim-ncpdk/dante.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, workflow := range []string{"deploy-dsx-os-sim-ncpdk", "check-dsx-os-sim-ncpdk", "destroy-dsx-os-sim-ncpdk"} {
		invocations, ok := conf.Workflows[workflow]
		if !ok || len(invocations) == 0 {
			t.Fatalf("the example has no %s workflow", workflow)
		}
		for i, invocation := range invocations {
			init, ok := initFuncNames[invocation.Name]
			if !ok {
				t.Fatalf("%s step %d uses unregistered task %s", workflow, i, invocation.Name)
			}
			stepConfig, err := conf.WithTaskInvocationConfig(invocation)
			if err != nil {
				t.Fatalf("%s step %d (%s) config: %v", workflow, i, invocation.Name, err)
			}
			if _, err := init(stepConfig); err != nil {
				t.Errorf("%s step %d (%s) init: %v", workflow, i, invocation.Name, err)
			}
		}
	}
}

// The README's secrets table names every secret the example's tasks read from the environment, including the ones an
// empty artifact registry needs (vmctl's private sources and the InfraSim source).
func TestDsxOsSimNcpdkExampleREADMEListsSecrets(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "docs", "examples", "dsx", "dsx-os-sim-ncpdk")
	readme, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"DSX_SITE_REGISTRY_USER", "DSX_SITE_REGISTRY_TOKEN", "DSX_SITE_GIT_TOKEN",
		"DSX_SITE_STRATUM_GIT_TOKEN", "NGC_CLI_API_KEY", "NCPDK_GIT_TOKEN", "DEPLOYCTL_GIT_TOKEN"} {
		if !strings.Contains(string(readme), "`"+name+"`") {
			t.Errorf("README.md does not list %s", name)
		}
	}
	example, err := os.ReadFile(filepath.Join(dir, "dante.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(example), "stratum_repository:") || !strings.Contains(string(readme), "`stratum_repository`") {
		t.Error("the example does not say where to set stratum_repository")
	}
}
