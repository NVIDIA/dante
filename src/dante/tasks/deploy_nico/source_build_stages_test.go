// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/creasty/defaults"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	"gotest.tools/v3/assert"
)

func sourceBuildConfig(t *testing.T) types.Config {
	t.Helper()
	conf := skippedDeployConfig()
	conf.DPFLifecycle.Enabled, conf.VMLifecycle = boolPtr(true), boolPtr(true)
	conf.InstallNicoVmPrereqs.Skip = boolPtr(false)
	conf.InstallNicoVmPrereqs.WorkingDirectory = "/srv/nico/vms"
	conf.InstallNicoVmPrereqs.RemoteVMBinaryPath = "/usr/local/bin/vm"
	assert.NilError(t, defaults.Set(&conf.BuildNicoVmImages))
	assert.NilError(t, defaults.Set(&conf.BuildNicoVmRuntime))
	conf.BuildNicoVmImages.Enabled, conf.BuildNicoVmRuntime.Enabled = boolPtr(true), boolPtr(true)
	images := &conf.BuildNicoVmImages
	images.Architecture = "arm64"
	images.Local, conf.BuildNicoVmRuntime.Local = boolPtr(false), boolPtr(false)
	images.WorkingDirectory = conf.InstallNicoVmPrereqs.WorkingDirectory
	images.SourcePath, images.VMBinaryPath, images.ScoutBinaryPath = "/srv/nico/source", "/srv/nico/vms/bin/vm", "/srv/nico/source/scout"
	images.Registry, images.ImageTag = "registry.example.invalid/nico", "pinned"
	images.ImageRegistry.Repository = images.Registry
	conf.BuildNicoVmRuntime.WorkingDirectory = images.WorkingDirectory
	conf.BuildNicoVmRuntime.ImageRegistry = images.ImageRegistry
	return conf
}

func dryRunSourceStages(t *testing.T) {
	t.Helper()
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
}

func TestVMArtifactStagesRequireSelectedLifecycle(t *testing.T) {
	conf := types.Config{}
	assert.NilError(t, validateArtifactBuildStages(conf))
	conf.BuildNicoVmImages.Enabled = boolPtr(true)
	assert.ErrorContains(t, validateArtifactBuildStages(conf), "dpf_lifecycle")
	conf.DPFLifecycle.Enabled, conf.VMLifecycle = boolPtr(true), boolPtr(true)
	assert.NilError(t, validateArtifactBuildStages(conf))
	conf.VMLifecycle = boolPtr(false)
	assert.ErrorContains(t, validateArtifactBuildStages(conf), "vm_lifecycle")
}

func TestVMArtifactStagesRunAfterPrerequisitesAndContinueIntoDPF(t *testing.T) {
	dryRunSourceStages(t)
	conf := sourceBuildConfig(t)
	// An invalid later stage proves there is no successful early return.
	conf.PrepareNicoDpf.Skip, conf.PrepareNicoDpf.DPF.Enabled = boolPtr(false), boolPtr(true)
	out, err := (Task{conf: conf, workflowConf: workflowConfig(conf, nil)}).Run(tasks.WorkflowResults{})
	assert.Assert(t, err != nil)
	assert.Assert(t, out.DeployNico.InstallNicoVmPrereqs != nil)
	assert.Assert(t, out.DeployNico.BuildNicoVmImages != nil)
	assert.Assert(t, out.DeployNico.BuildNicoVmRuntime != nil, "runtime was not reached: %v", err)
	assert.Equal(t, out.DeployNico.BuildNicoVmRuntime.WorkingDirectory, conf.InstallNicoVmPrereqs.WorkingDirectory)
	assert.Assert(t, !out.DeployNico.BuildNicoVmImages.Complete && !out.DeployNico.BuildNicoVmRuntime.Complete)
}

func TestVMImageFailureStopsRuntimeAndDPFPreparation(t *testing.T) {
	dryRunSourceStages(t)
	conf := sourceBuildConfig(t)
	conf.BuildNicoVmImages.SourcePath = ""
	conf.PrepareNicoDpf.Skip = boolPtr(false)
	out, err := (Task{conf: conf, workflowConf: workflowConfig(conf, nil)}).Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "source_path is required")
	assert.Assert(t, out.DeployNico.InstallNicoVmPrereqs != nil)
	assert.Assert(t, out.DeployNico.BuildNicoVmRuntime == nil)
	assert.Assert(t, out.DeployNico.PrepareNicoDpf == nil)
}

func TestSimulatorServicesUseThisInvocationsImagesBeforeNICoReleases(t *testing.T) {
	dryRunSourceStages(t)
	conf := skippedDeployConfig()
	assert.NilError(t, defaults.Set(&conf.BuildNicoSimulatorImages))
	conf.BuildNicoSimulatorImages.Skip = boolPtr(false)
	conf.BuildNicoSimulatorImages.SourceRoot = "/srv/nico/simulators"
	conf.BuildNicoSimulatorImages.StratumRepository = "https://example.invalid/stratum.git"
	conf.BuildNicoSimulatorImages.StratumRevision = strings.Repeat("a", 40)
	conf.BuildNicoSimulatorImages.RMSRevision = strings.Repeat("b", 40)
	conf.BuildNicoSimulatorImages.Registry = "registry.example.invalid/simulators"
	assert.NilError(t, defaults.Set(&conf.DeployRms))
	conf.DeployRms.Enabled = boolPtr(true)
	conf.DeployRms.ChartPath = "/srv/nico/simulators/nv-rms/helm"
	conf.DeployRms.Insecure = boolPtr(true)
	assert.NilError(t, defaults.Set(&conf.DeployStratumSim))
	conf.DeployStratumSim.Enabled = boolPtr(true)
	workspace := t.TempDir()
	dataset := filepath.Join(workspace, "equipment.yaml")
	assert.NilError(t, os.WriteFile(dataset, []byte("name: fixture\nequipment:\n  - label: compute-01\n    type: dgx-h100\n    protocols:\n      - type: Redfish\n        address: 0.0.0.0\n        port: 10000\n"), 0600))
	conf.DeployStratumSim.DatasetFile = dataset
	conf.DeployNicoCore.Skip = boolPtr(false) // Deliberately invalid later release.
	workflow := workflowConfig(conf, nil)
	workflow.Global.WorkspaceDir = workspace
	out, err := (Task{conf: conf, workflowConf: workflow}).Run(tasks.WorkflowResults{})
	assert.Assert(t, err != nil)
	assert.Assert(t, out.DeployNico.BuildNicoSimulatorImages != nil)
	assert.Assert(t, out.DeployNico.DeployRms != nil)
	assert.Equal(t, out.DeployNico.DeployRms.Image, out.DeployNico.BuildNicoSimulatorImages.RMSImage)
	assert.Equal(t, out.DeployNico.DeployRms.Validation, "dry-run")
	assert.Assert(t, out.DeployNico.DeployStratumSim != nil && out.DeployNico.DeployStratumSim.Planned)
	assert.Equal(t, out.DeployNico.DeployStratumSim.APIURL, "")
	assert.Assert(t, out.DeployRms == nil && out.DeployStratumSim == nil)
}

func TestRMSFailureStopsSimulatorAndNICoReleases(t *testing.T) {
	dryRunSourceStages(t)
	conf := skippedDeployConfig()
	conf.DeployRms.Enabled = boolPtr(true) // No image/source: invalid request.
	conf.DeployStratumSim.Enabled = boolPtr(true)
	conf.DeployNicoCore.Skip = boolPtr(false)
	out, err := (Task{conf: conf, workflowConf: workflowConfig(conf, nil)}).Run(tasks.WorkflowResults{})
	assert.Assert(t, err != nil)
	assert.Assert(t, out.DeployNico.DeployStratumSim == nil)
	assert.Assert(t, out.DeployNico.DeployNicoCore == nil)
}

func TestPrerequisiteFailureStopsVMArtifactBuilds(t *testing.T) {
	dryRunSourceStages(t)
	conf := sourceBuildConfig(t)
	conf.InstallNicoVmPrereqs.WorkingDirectory = ""
	out, err := (Task{conf: conf, workflowConf: workflowConfig(conf, nil)}).Run(tasks.WorkflowResults{})
	assert.Assert(t, err != nil)
	assert.Assert(t, out.DeployNico.BuildNicoVmImages == nil)
	assert.Assert(t, out.DeployNico.BuildNicoVmRuntime == nil)
}
