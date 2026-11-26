// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"gotest.tools/v3/assert"
	"testing"
)

func TestWorkflowEnvConfig(t *testing.T) {
	testYaml := `
tasks:
    deploy_gxcache:
        version: ""
`
	t.Setenv("DANTE_TASKS_DEPLOYGXCACHE_VERSION", "1.8.1")
	conf := createConfig(t, testYaml)
	assert.Equal(t, conf.Tasks.DeployGxcache.Version, "1.8.1")
}

func TestTaskControlConfigBasics(t *testing.T) {
	testYaml := `
tasks:
    deploy_gxcache:
        skip: true
`
	conf := createConfig(t, testYaml)
	cc := conf.GetTaskControlConfig("deploy_gxcache")
	assert.Assert(t, cc.Skip)
	assert.Assert(t, cc.MaxRetries == 1)
	assert.Assert(t, cc.MinSuccesses == 1)
}
