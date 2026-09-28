// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_rms

import (
	"testing"

	"github.com/creasty/defaults"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	buildtypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_simulator_images/types"
	deploytypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_rms/types"
	"gotest.tools/v3/assert"
)

func TestDryRunUsesNestedSimulatorBuildImage(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	for _, explicitImage := range []bool{false, true} {
		insecure := true
		conf := types.Config{ChartPath: "/srv/rms/helm", Insecure: &insecure}
		assert.NilError(t, defaults.Set(&conf))
		want := "registry.example.invalid/rms:build123"
		if explicitImage {
			conf.ImageRepository, conf.ImageTag = "registry.example.invalid/override", "v1.2.3"
			want = conf.ImageRepository + ":" + conf.ImageTag
		}
		input := tasks.WorkflowResults{DeployNico: &deploytypes.Result{
			BuildNicoSimulatorImages: &buildtypes.Result{RMSImage: "registry.example.invalid/rms:build123"},
		}}
		result, err := (Task{conf: conf}).Run(input)
		assert.NilError(t, err)
		assert.Assert(t, result.DeployNicoRms != nil)
		assert.Equal(t, result.DeployNicoRms.Image, want)
		assert.Equal(t, result.DeployNicoRms.Validation, "dry-run")
	}
}
