// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package prepare_nico_lab_config

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"

	"github.com/creasty/defaults"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	registrytypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/deploy_nico_registry/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/prepare_nico_lab_config/types"
	"gotest.tools/v3/assert"
)

func TestConfigDefaultsUseIsolatedLabNetworks(t *testing.T) {
	config := types.Config{}
	assert.NilError(t, defaults.Set(&config))
	assert.Equal(t, config.LabAdminCIDR, "192.168.176.0/24")
	assert.Equal(t, config.LabOOBCIDR, "10.96.64.0/24")
	assert.Equal(t, config.SchedulableNodes, 2)
	assert.Equal(t, config.PostgresReplicas, 1)
	assert.Equal(t, config.VaultReplicas, 1)
	assert.Assert(t, config.DPF.Enabled != nil && *config.DPF.Enabled)
	assert.Equal(t, config.RMS.APIURL, "")
	assert.Assert(t, config.RMS.EnforceTLS != nil && *config.RMS.EnforceTLS)
}

func TestPrepareNicoLabConfigDryRunDelegatesGeneratedLabTransform(t *testing.T) {
	previousMode := dante_exec.DefaultExecMode
	previousRecordFile := dante_exec.DefaultRecordFile
	dante_exec.DefaultExecMode = "dry-run"
	dante_exec.DefaultRecordFile = filepath.Join(t.TempDir(), "actions.jsonl")
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
		dante_exec.DefaultRecordFile = previousRecordFile
	})

	replaceExisting := true
	dpfEnabled := true
	rmsTLS := false
	task := stage{
		conf: types.Config{
			SourcePath:           "/srv/nico/infra-controller",
			OutputPath:           "/srv/nico/infra-controller-dante-lab",
			ReplaceExisting:      &replaceExisting,
			DPF:                  types.DPFConfig{Enabled: &dpfEnabled},
			RMS:                  types.RMSConfig{APIURL: "http://rms-api-server.rack-manager.svc.cluster.local:8801", EnforceTLS: &rmsTLS},
			SiteName:             "nico-local-lab",
			MetalLBInternalRange: "192.168.49.200-192.168.49.220",
			MetalLBExternalRange: "192.168.49.221-192.168.49.230",
			LabAdminCIDR:         "192.168.176.0/24",
			LabOOBCIDR:           "10.96.64.0/24",
			SchedulableNodes:     1,
			PostgresReplicas:     1,
			VaultReplicas:        1,
		},
		workflowConf: tasks.WorkflowConfig{},
	}
	result := &stages.Results{}
	result.DeployNicoRegistry = &registrytypes.Result{Endpoint: "dsx-local.example:5042"}
	err := task.run(result)
	assert.NilError(t, err)
	assert.Assert(t, result.PrepareNicoLabConfig != nil)
	assert.Equal(t, result.PrepareNicoLabConfig.ChartSelection, task.conf.ChartSelectionFingerprint())
	assert.Equal(t, result.PrepareNicoLabConfig.SourcePath,
		"/srv/nico/infra-controller-dante-lab")
	assert.Equal(t, result.PrepareNicoLabConfig.LabOOBCIDR, "10.96.64.0/24")
	assert.Assert(t, result.PrepareNicoLabConfig.DPFEnabled)
	assert.Equal(t, result.PrepareNicoLabConfig.RMSAPIURL, task.conf.RMS.APIURL)
	assert.Assert(t, !result.PrepareNicoLabConfig.RMSEnforceTLS)

	actions, err := os.ReadFile(dante_exec.DefaultRecordFile)
	assert.NilError(t, err)
	assert.Equal(t, strings.Count(string(actions), `"action":"ssh run script"`), 1)
	assert.Assert(t, strings.Contains(string(actions), `"action":"configure NICo RMS connection"`))

	// The recorded SSH action includes the script hash. Changing only the
	// advertised registry must change the script sent to the build host.
	dante_exec.DefaultRecordFile = filepath.Join(t.TempDir(), "second.jsonl")
	result.DeployNicoRegistry.Endpoint = "another.example:5042"
	assert.NilError(t, task.run(result))
	other, err := os.ReadFile(dante_exec.DefaultRecordFile)
	assert.NilError(t, err)
	assert.Assert(t, !bytes.Equal(actions, other))
}
