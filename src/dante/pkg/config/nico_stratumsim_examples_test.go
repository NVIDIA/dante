// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"gotest.tools/v3/assert"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSeparateStratumSIMWorkflows(t *testing.T) {
	for _, phase := range []string{"deploy", "destroy"} {
		path := filepath.Join("..", "..", "..", "..", "docs", "examples", "dsx", "stratumsim", "dante-"+phase+"-nico-stratumsim.yaml")
		data, err := os.ReadFile(path)
		assert.NilError(t, err)
		repo, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
		assert.NilError(t, err)
		validation := strings.Replace(string(data), "  exec_mode: standard", "  exec_mode: dry-run", 1)
		validation += "\ntofu:\n  iac_directory: " + filepath.Join(repo, "iac") + "\n"
		copyPath := filepath.Join(t.TempDir(), filepath.Base(path))
		assert.NilError(t, os.WriteFile(copyPath, []byte(validation), 0600))
		conf, err := LoadWorkflowConfig(copyPath)
		assert.NilError(t, err)
		assert.Assert(t, len(conf.Workflows[phase+"-nico-stratumsim"]) > 0)
		for _, flow := range conf.Workflows {
			for _, task := range flow {
				for _, excluded := range []string{"machine-a-tron", "mock-aifactory", "nico-vm", "machine-flow", "deregister-nico-machines"} {
					assert.Assert(t, !strings.Contains(task.Name, excluded), task.Name)
				}
				assert.Assert(t, task.Name != "deploy-nico-stratumsim" && task.Name != "destroy-nico-stratumsim", "workflow name accidentally used as a task")
			}
		}
		assert.Equal(t, conf.Global.BlockOnExit, "always")
		assert.Assert(t, *conf.Global.Visualizer.Enabled)
		if phase == "deploy" {
			assert.Equal(t, conf.Tasks.DeployNicoStratumSim.RedfishProxyImage, "")
			assert.Assert(t, *conf.Tasks.IntegrateNicoStratumSim.SimulateHostLifecycle)
			assert.Assert(t, !*conf.Tasks.IntegrateNicoStratumSim.RecreateLinkedMachine)
			assert.Assert(t, *conf.Tasks.DeployNico.PrepareNicoLabConfig.StratumSIMBMCProxy)
			assert.Assert(t, *conf.Tasks.DeployNico.PrepareNicoLabConfig.StratumSIMHostLifecycle)
			assert.Equal(t, conf.Tasks.DeployNico.ValidateNico.ExpectedMachineCount, 1)
		}
	}
}
