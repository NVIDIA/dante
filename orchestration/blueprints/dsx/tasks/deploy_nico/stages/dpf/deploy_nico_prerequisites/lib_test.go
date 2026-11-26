// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_prerequisites

import (
	"testing"

	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/deploy_nico_prerequisites/types"
	"gotest.tools/v3/assert"
)

func TestPrerequisitesEnvironmentSelectsDPFMode(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		enabled    bool
	}{
		{name: "disabled", want: "true"},
		{name: "enabled", enabled: true, want: "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			environment := prerequisitesEnvironment(types.Config{
				DPF:         types.DPFConfig{Enabled: &tc.enabled},
				Environment: map[string]string{"KEEP": "value"},
			})
			assert.Equal(t, environment["NICO_SKIP_DPF"], tc.want)
			assert.Equal(t, environment["KEEP"], "value")
		})
	}
}

func TestPrerequisitesEnvironmentAddsDPFNetworkValues(t *testing.T) {
	enabled := true
	environment := prerequisitesEnvironment(types.Config{DPF: types.DPFConfig{Enabled: &enabled, DPUInterface: "eno1", DPUClusterVIP: "192.0.2.10"}})
	assert.Equal(t, environment["NICO_DPF_DPU_INTERFACE"], "eno1")
	assert.Equal(t, environment["NICO_DPF_DPU_CLUSTER_VIP"], "192.0.2.10")
}

func TestPrerequisitesPreserveStandaloneDPFOwnership(t *testing.T) {
	enabled := true
	conf := types.Config{DPF: types.DPFConfig{Enabled: &enabled, DPUInterface: "oob"}, Environment: map[string]string{"NICO_SKIP_DPF": "true"}}
	environment := prerequisitesEnvironment(conf)
	assert.Equal(t, environment["NICO_SKIP_DPF"], "true")
	assert.Equal(t, environment["NICO_DPF_DPU_INTERFACE"], "oob")
	assert.Equal(t, len(conf.Environment), 1)
}
