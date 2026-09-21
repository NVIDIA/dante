// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"testing"

	"gotest.tools/v3/assert"
)

// One line under global.defaults selects the LaunchLayer chart version for
// every task that deploys it, and a task keeps its own explicit value.
func TestLaunchLayerVersionIsOneSetting(t *testing.T) {
	conf := createConfig(t, `
global:
  defaults:
    launch_layer_version: v1.1.35
tasks:
  enable-vmaas-dh-services:
    launch_layer_version: v1.1.36
`)
	assert.Equal(t, conf.Tasks.DeployLaunchLayerCsc.LaunchLayerVersion, "v1.1.35")
	assert.Equal(t, conf.Tasks.DeployLaunchLayerDh.LaunchLayerVersion, "v1.1.35")
	assert.Equal(t, conf.Tasks.EnableVmaasDhServices.LaunchLayerVersion, "v1.1.36")
}
