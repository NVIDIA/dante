// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"

	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_core/types"
	"gotest.tools/v3/assert"
)

func TestDeployNicoCoreDryRunIncludesReadinessGate(t *testing.T) {
	previousMode := exec.DefaultExecMode
	previousRecordFile := exec.DefaultRecordFile
	exec.DefaultExecMode = "dry-run"
	exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	t.Cleanup(func() {
		exec.DefaultExecMode = previousMode
		exec.DefaultRecordFile = previousRecordFile
	})

	task := stage{
		conf:         types.Config{Config: shared.Config{SourcePath: "/srv/nico"}},
		workflowConf: tasks.WorkflowConfig{},
	}
	result := &stages.Results{}
	err := task.run(result)
	assert.NilError(t, err)
	assert.Assert(t, result.DeployNicoCore != nil)
	assert.Equal(t, result.DeployNicoCore.Release, "nico")
	assert.Equal(t, result.DeployNicoCore.Namespace, "nico-system")

	actions, err := os.ReadFile(exec.DefaultRecordFile)
	assert.NilError(t, err)
	// Three remote scripts: the event-bus wiring probe (nothing to preserve
	// in a dry run), the PostgreSQL readiness gate, and the Helm deploy.
	assert.Equal(t, strings.Count(string(actions), `"action":"ssh run script"`), 3)
}

// The wiring wire-nico-event-bus set on the live release rides along with
// the task's own values: nested under nico-api, merged with any configured
// dotted nico-api keys, and never overriding an explicitly configured key.
func TestWithPreservedValues(t *testing.T) {
	configured := map[string]any{
		"global.image.tag":           "abc",
		"nico-api.replicas":          2,
		"nico-api":                   map[string]any{"dsxExchangeEventBusConfig": "configured-wins"},
		"nico-dsx-exchange-consumer": map[string]any{"enabled": false},
	}
	preserved := map[string]any{"nico-api": map[string]any{
		"dsxExchangeEventBusConfig": "{enabled=true}",
		"extraEnv":                  []any{map[string]any{"name": "X", "value": "1"}},
	}}
	out := withPreservedValues(configured, preserved)
	assert.Equal(t, out["global.image.tag"], "abc")
	api := out["nico-api"].(map[string]any)
	assert.Equal(t, api["dsxExchangeEventBusConfig"], "configured-wins")
	assert.Equal(t, api["replicas"], 2)
	assert.Assert(t, api["extraEnv"] != nil)
	assert.Equal(t, out["nico-dsx-exchange-consumer"].(map[string]any)["enabled"], false)
	// The inputs are not mutated.
	assert.Equal(t, len(configured["nico-api"].(map[string]any)), 1)

	out = withPreservedValues(nil, preserved)
	assert.Equal(t, out["nico-api"].(map[string]any)["dsxExchangeEventBusConfig"], "{enabled=true}")
}
