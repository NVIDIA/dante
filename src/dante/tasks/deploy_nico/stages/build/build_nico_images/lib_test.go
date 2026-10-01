// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_nico_images

import (
	"slices"
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"

	"github.com/creasty/defaults"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	task_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images/types"
	"gotest.tools/v3/assert"
)

func TestConfigDefaults(t *testing.T) {
	config := task_types.Config{}
	assert.NilError(t, defaults.Set(&config))
	assert.Equal(t, config.BuilderName, "dante-nico")
	assert.Equal(t, config.PackagingBuilderName, "")
	assert.Equal(t, config.BFBKernelVersion, "")
	assert.Equal(t, config.TimeoutSeconds, 28800)
	assert.Assert(t, config.RegistryInsecure != nil && *config.RegistryInsecure)
	assert.Assert(t, config.IncludeMachineATron != nil && *config.IncludeMachineATron)
	assert.Assert(t, config.DPF.Enabled != nil && *config.DPF.Enabled)
	assert.Equal(t, config.DPF.ChartVersion, "0.1.0")
}

func TestBuildNicoImagesDryRunIncludesMachineATronByDefault(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })
	config := task_types.Config{
		SourcePath: "/srv/nico/infra-controller", Registry: "registry.example/nico", Tag: "abc123",
	}
	assert.NilError(t, defaults.Set(&config))
	task := stage{conf: config}

	results := &stages.Results{}

	err := task.run(results)
	assert.NilError(t, err)
	assert.Assert(t, results.BuildNicoImages != nil)
	assert.Equal(t, results.BuildNicoImages.SourcePath, "/srv/nico/infra-controller")
	assert.Assert(t, slices.Contains(results.BuildNicoImages.Images, "machine-a-tron"))
}

func TestBuildNicoImagesDryRunCanExcludeMachineATron(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })
	includeMachineATron := false
	config := task_types.Config{
		SourcePath: "/srv/nico/infra-controller", Registry: "registry.example/nico", Tag: "abc123",
		IncludeMachineATron: &includeMachineATron,
	}
	assert.NilError(t, defaults.Set(&config))
	task := stage{conf: config}

	results := &stages.Results{}

	err := task.run(results)
	assert.NilError(t, err)
	assert.Assert(t, results.BuildNicoImages != nil)
	assert.Assert(t, !slices.Contains(results.BuildNicoImages.Images, "machine-a-tron"))
}

func TestBuildNicoImagesDryRunIncludesDPFArtifacts(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })
	enabled := true
	config := task_types.Config{
		SourcePath: "/srv/nico/infra-controller", Registry: "registry.example/nico", Tag: "test-dpf",
		DPF: task_types.DPFConfig{Enabled: &enabled, ChartVersion: "0.2.0"},
	}
	assert.NilError(t, defaults.Set(&config))
	results := &stages.Results{}
	err := (stage{conf: config}).run(results)
	assert.NilError(t, err)
	assert.Assert(t, results.BuildNicoImages.DPFEnabled)
	for _, name := range []string{"forge-dpu-agent", "forge-dhcp-server", "carbide-fmds", "otelcol-contrib", "transceiver-exporter"} {
		assert.Assert(t, slices.Contains(results.BuildNicoImages.Images, name))
	}
	assert.DeepEqual(t, results.BuildNicoImages.DPFCharts, []string{
		"oci://registry.example/nico/nico-dpu-agent:0.2.0",
		"oci://registry.example/nico/nico-dhcp-server:0.2.0",
		"oci://registry.example/nico/nico-fmds:0.2.0",
		"oci://registry.example/nico/nico-otelcol:0.2.0",
	})
}
