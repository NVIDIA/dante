// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"gotest.tools/v3/assert"
	"testing"
)

func TestDefaultsBasics(t *testing.T) {
	testYaml := `
global:
    defaults:
        version: "valid"
tasks:
    deploy-gxcache:
        version: ""
    deploy-ucc:
        version: ""
`
	c := createConfig(t, testYaml)
	c, err := applyConfiguredDefaults(c)
	assert.NilError(t, err)

	assert.DeepEqual(t, c.Tasks.DeployGxcache.Version, "valid")
	assert.DeepEqual(t, c.Tasks.DeployUcc.Version, "valid")
}

func TestDefaultsDefaultTag(t *testing.T) {
	testYaml := `
global:
    defaults:
      version: "1.9.1"
tasks:
    deploy-ucc:
      # no need to specify microk8s section. If the section is present, it will still be overridden.
    deploy-gxcache:
      version: "1.9.0"
`
	c := createConfig(t, testYaml)
	c, err := applyConfiguredDefaults(c)
	assert.NilError(t, err)
	assert.DeepEqual(t, c.Tasks.DeployGxcache.Version, "1.9.0")
	assert.DeepEqual(t, c.Tasks.DeployUcc.Version, "1.9.1")
}

func TestDefaultsZero(t *testing.T) {
	testYaml := `
global:
    defaults:
        version: "invalid"
tasks:
    deploy-gxcache:
        version: "valid"
    deploy-ucc:
        version: "valid"
`
	c := createConfig(t, testYaml)
	c, err := applyConfiguredDefaults(c)
	assert.NilError(t, err)

	assert.DeepEqual(t, c.Tasks.DeployGxcache.Version, "valid")
	assert.DeepEqual(t, c.Tasks.DeployUcc.Version, "valid")
}
