// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/config"
	"gotest.tools/v3/assert"
)

const repositoryRoot = "../../../.."

// Every shipped workspace that configures deploy-nico must pass task
// initialization. A setting that only fails once its stage runs costs the
// whole control-plane deployment first.
func TestShippedNicoWorkspacesPassInitTask(t *testing.T) {
	var files []string
	for _, pattern := range []string{
		"docs/examples/dsx/*.yaml",
		"docs/examples/dsx/*/*.yaml",
		"ci/dsx-nico-workspace/*/*.yaml",
		"ci/dsx-nico-workspace/*/*/*.yaml",
		"ci/workspaces/dsx/*.yaml",
	} {
		matches, err := filepath.Glob(filepath.Join(repositoryRoot, pattern))
		assert.NilError(t, err)
		files = append(files, matches...)
	}
	checked := 0
	for _, file := range files {
		source, err := os.ReadFile(file)
		assert.NilError(t, err)
		if !strings.Contains(string(source), "\n  deploy-nico:\n") {
			continue
		}
		name, _ := filepath.Rel(repositoryRoot, file)
		t.Run(name, func(t *testing.T) {
			conf, err := config.LoadWorkflowConfig(file)
			assert.NilError(t, err)
			_, err = InitTask(conf)
			assert.NilError(t, err)
		})
		checked++
	}
	assert.Assert(t, checked >= 6, "found only %d workspaces that configure deploy-nico", checked)
}

// testdata/dpf-canonical-workspace is a frozen copy of the generated canonical
// DPF workspace, with placeholder hosts, from before the DPF template dropped
// the settings that deploy-nico-vms now ignores. It is not a snapshot that the
// generator refreshes: later changes to the deploy-nico checks must keep
// accepting it, so that workspaces generated earlier still load. Replace it
// with the workspace that the fresh-host E2E for this change runs once that
// run passes.
func TestInitTaskAcceptsTheFrozenCanonicalDPFWorkspace(t *testing.T) {
	matches, err := filepath.Glob("testdata/dpf-canonical-workspace/*.yaml")
	assert.NilError(t, err)
	assert.Equal(t, len(matches), 3)
	for _, file := range matches {
		t.Run(filepath.Base(file), func(t *testing.T) {
			source, err := os.ReadFile(file)
			assert.NilError(t, err)
			if !strings.Contains(string(source), "\n  deploy-nico:\n") {
				return // the destroy-only file
			}
			conf, err := config.LoadWorkflowConfig(file)
			assert.NilError(t, err)
			deploy := conf.Tasks.DeployNico
			assert.Assert(t, *deploy.VMLifecycle && *deploy.DPFLifecycle.Enabled && *deploy.DeployNicoVms.DPF.Enabled)
			_, err = InitTask(conf)
			assert.NilError(t, err)
		})
	}
}
