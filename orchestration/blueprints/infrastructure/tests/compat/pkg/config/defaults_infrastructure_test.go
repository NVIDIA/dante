// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"gotest.tools/v3/assert"
	"testing"
)

func TestDefaultsNested(t *testing.T) {
	testYaml := `
global:
    defaults:
      eks:
        base_domain: "valid"
tasks:
    deploy_k8s:
      eks:
        base_domain: ""
`
	c := createConfig(t, testYaml)
	c, err := applyConfiguredDefaults(c)
	assert.NilError(t, err)

	assert.DeepEqual(t, c.Tasks.DeployK8s.EKS.BaseDomain, "valid")
}

func TestDefaultsStringSlice(t *testing.T) {
	testYaml := `
global:
    defaults:
        eks:
            availability_zones: ["a", "b"]
tasks:
    deploy-k8s: {}
    destroy-k8s: {}
`
	c := createConfig(t, testYaml)
	c, err := applyConfiguredDefaults(c)
	assert.NilError(t, err)

	t.Logf("%+v", c.Tasks.DeployK8s.EKS.AvailabilityZones)
	assert.DeepEqual(t, c.Tasks.DeployK8s.EKS.AvailabilityZones, []string{"a", "b"})
	assert.DeepEqual(t, c.Tasks.DestroyK8s.EKS.AvailabilityZones, []string{"a", "b"})
}
