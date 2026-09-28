// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_machine_a_tron

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	dntypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	configure_nico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/configure_nico/types"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/simulator/destroy_nico_machine_a_tron/types"
	"gotest.tools/v3/assert"
)

func TestDestroyNicoMachineATronRequiresConfirmation(t *testing.T) {
	withDryRun(t)
	task := stage{conf: types.Config{SourcePath: "/srv/nico"}}
	err := task.run(&stages.Results{})
	assert.ErrorContains(t, err, "confirm: true")
	assert.ErrorContains(t, err, "simulation-only")
}

func TestDestroyNicoMachineATronSkipDoesNotConnect(t *testing.T) {
	recordFile := withDryRun(t)
	skipped := true
	task := stage{conf: types.Config{Skip: &skipped}}

	result := &stages.Results{}

	err := task.run(result)
	assert.NilError(t, err)
	assert.Assert(t, result.DestroyNicoMachineATron == nil)
	_, statErr := os.Stat(recordFile)
	assert.Assert(t, os.IsNotExist(statErr), "skipped task must not connect over SSH")
}

func TestDestroyNicoMachineATronRequiresSourcePathBeforeConnecting(t *testing.T) {
	recordFile := withDryRun(t)
	confirmed := true
	task := stage{conf: types.Config{Confirm: &confirmed}}

	err := task.run(&stages.Results{})
	assert.ErrorContains(t, err, "requires source_path or a configure-nico result with source_path")
	_, statErr := os.Stat(recordFile)
	assert.Assert(t, os.IsNotExist(statErr), "task must not connect over SSH when source_path is missing")
}

func TestDestroyNicoMachineATronDryRun(t *testing.T) {
	recordFile := withDryRun(t)
	confirmed := true
	deleteNamespace := true
	task := stage{
		conf: types.Config{
			Confirm: &confirmed, SourcePath: "/srv/nico", DeleteNamespace: &deleteNamespace,
		},
		workflowConf: tasks.WorkflowConfig{},
	}

	result := &stages.Results{}

	err := task.run(result)
	assert.NilError(t, err)
	assert.Assert(t, result.DestroyNicoMachineATron != nil)
	assert.Equal(t, result.DestroyNicoMachineATron.SourcePath, "/srv/nico")
	assert.Equal(t, result.DestroyNicoMachineATron.Release, "nico-machine-a-tron")
	assert.Equal(t, result.DestroyNicoMachineATron.Namespace, "nico-mat")
	assert.Assert(t, result.DestroyNicoMachineATron.Removed)
	assert.Assert(t, result.DestroyNicoMachineATron.NamespaceRemoved)

	actions, err := os.ReadFile(recordFile)
	assert.NilError(t, err)
	assert.Equal(t, strings.Count(string(actions), `"action":"ssh run script"`), 1)
	assert.Assert(t, strings.Contains(string(actions), "MAT_NAMESPACE"))
}

func TestDestroyNicoMachineATronUsesConfigureNicoSource(t *testing.T) {
	withDryRun(t)
	confirmed := true
	task := stage{conf: types.Config{Confirm: &confirmed}}

	result := &stages.Results{Deploy: dntypes.Result{
		ConfigureNico: &configure_nico.Result{SourcePath: "/results/nico"},
	}}

	err := task.run(result)
	assert.NilError(t, err)
	assert.Assert(t, result.DestroyNicoMachineATron != nil)
	assert.Equal(t, result.DestroyNicoMachineATron.SourcePath, "/results/nico")
}

func TestDestroyNicoMachineATronForwardsCleanupConfiguration(t *testing.T) {
	confirmed := true
	deleteNamespace := true
	keepDatabase := true
	keepCore := true
	keepVault := true
	keepDPF := true
	forceWithoutRelease := true
	task := stage{conf: types.Config{
		Confirm: &confirmed, DeleteNamespace: &deleteNamespace,
		ForceCleanupWithoutRelease: &forceWithoutRelease,
		WaitTimeoutSeconds:         617, KeepDatabase: &keepDatabase,
		KeepNicoCoreConfig: &keepCore, KeepVaultCredential: &keepVault,
		KeepDPFCustomResources: &keepDPF,
	}}

	request := task.destroyRequest("/srv/nico", "mat-custom")
	assert.Equal(t, request.SourcePath, "/srv/nico")
	assert.Equal(t, request.Namespace, "mat-custom")
	assert.Equal(t, request.WaitTimeoutSeconds, 617)
	assert.Assert(t, request.Confirm)
	assert.Assert(t, request.ForceCleanupWithoutRelease)
	assert.Assert(t, request.DeleteNamespace)
	assert.Assert(t, request.KeepDatabase)
	assert.Assert(t, request.KeepNicoCoreConfig)
	assert.Assert(t, request.KeepVaultCredential)
	assert.Assert(t, request.KeepDPFCustomResources)
}

func withDryRun(t *testing.T) string {
	t.Helper()
	previousMode := exec.DefaultExecMode
	previousRecordFile := exec.DefaultRecordFile
	exec.DefaultExecMode = "dry-run"
	exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	t.Cleanup(func() {
		exec.DefaultExecMode = previousMode
		exec.DefaultRecordFile = previousRecordFile
	})
	return exec.DefaultRecordFile
}
