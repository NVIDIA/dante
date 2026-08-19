// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	"testing"

	"gotest.tools/v3/assert"
)

func TestMachineATronRemoteValuesPathIsNotResolvedLocally(t *testing.T) {
	for _, valuesPath := range []string{"relative/mat.yaml", "~/mat.yaml"} {
		t.Run(valuesPath, func(t *testing.T) {
			conf := createConfig(t, fmt.Sprintf(`
tasks:
  nico-add-machine-a-tron-instance:
    values_path: %q
`, valuesPath))
			assert.Equal(t, conf.Tasks.NicoAddMachineATronInstance.ValuesPath, valuesPath)
		})
	}
}

func TestMachineATronInstallerSettingsUseConfiguredDefaults(t *testing.T) {
	conf := createConfig(t, `
tasks:
  nico-add-machine-a-tron-instance:
    values_path: /config/mat.yaml
    helm_qps: 0
    helm_burst_limit: 0
`)
	mat := conf.Tasks.NicoAddMachineATronInstance
	assert.Equal(t, mat.Mode, "override")
	assert.Equal(t, mat.HelmQPS, 15)
	assert.Equal(t, mat.HelmBurstLimit, 30)
	assert.Assert(t, mat.LifecycleHostCount != nil)
	assert.Equal(t, *mat.LifecycleHostCount, -1)
	assert.Assert(t, mat.LifecycleDPUPerHost != nil)
	assert.Equal(t, *mat.LifecycleDPUPerHost, -1)
}

func TestMachineATronLifecycleSettingsLoadFromYAML(t *testing.T) {
	conf := createConfig(t, `
tasks:
  nico-add-machine-a-tron-instance:
    values_path: /config/multipod.yaml
    lifecycle_host_count: 200
    lifecycle_dpu_per_host: 2
    mode: scale
    helm_qps: 12
    helm_burst_limit: 24
`)
	mat := conf.Tasks.NicoAddMachineATronInstance
	assert.Equal(t, mat.ValuesPath, "/config/multipod.yaml")
	assert.Assert(t, mat.LifecycleHostCount != nil)
	assert.Equal(t, *mat.LifecycleHostCount, 200)
	assert.Assert(t, mat.LifecycleDPUPerHost != nil)
	assert.Equal(t, *mat.LifecycleDPUPerHost, 2)
	assert.Equal(t, mat.Mode, "scale")
	assert.Equal(t, mat.HelmQPS, 12)
	assert.Equal(t, mat.HelmBurstLimit, 24)
}

func TestMachineATronExplicitZeroDPUCountIsPreserved(t *testing.T) {
	conf := createConfig(t, `
tasks:
  nico-add-machine-a-tron-instance:
    values_path: /config/hosts-without-dpus.yaml
    lifecycle_host_count: 20
    lifecycle_dpu_per_host: 0
`)
	mat := conf.Tasks.NicoAddMachineATronInstance
	assert.Assert(t, mat.LifecycleHostCount != nil)
	assert.Equal(t, *mat.LifecycleHostCount, 20)
	assert.Assert(t, mat.LifecycleDPUPerHost != nil)
	assert.Equal(t, *mat.LifecycleDPUPerHost, 0)
}
