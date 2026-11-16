// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"path/filepath"

	"testing"

	"gotest.tools/v3/assert"
)

func TestCanonicalNicoMicrok8sExamples(t *testing.T) {
	examplesDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "docs", "examples", "dsx"))
	for filename, workflow := range map[string]string{
		"dante-deploy-nico-microk8s.yaml":  "deploy-nico-microk8s",
		"dante-destroy-nico-microk8s.yaml": "destroy-nico-microk8s",
		"dante-nico-microk8s.yaml":         "deploy-and-destroy-nico-microk8s",
	} {
		conf, err := LoadWorkflowConfig(filepath.Join(examplesDir, filename))
		assert.NilError(t, err, filename)
		assert.Assert(t, conf.Workflows[workflow] != nil)
		assert.Equal(t, conf.Global.BlockOnExit, "always")
		assert.Assert(t, *conf.Global.Visualizer.Enabled)
		if filename != "dante-destroy-nico-microk8s.yaml" {
			assert.Assert(t, *conf.Tasks.DeployNico.VMLifecycle)
			assert.Assert(t, *conf.Tasks.DeployNico.DPFLifecycle.Enabled)
		}
		if filename != "dante-deploy-nico-microk8s.yaml" {
			assert.Assert(t, *conf.Tasks.DestroyNico.VMLifecycle)
			assert.Assert(t, *conf.Tasks.DestroyNico.DPFLifecycle.Enabled)
		}
	}
}

func TestNicoDPFExampleDeploysOnAFreshHost(t *testing.T) {
	conf, err := LoadWorkflowConfig(filepath.Join("..", "..", "..", "..", "docs", "examples", "dsx", "dante-nico-dpf.yaml"))
	assert.NilError(t, err)
	assert.Equal(t, conf.Global.BlockOnExit, "always")
	assert.Assert(t, *conf.Global.Visualizer.Enabled)
	deploy := conf.Tasks.DeployNico
	destroy := conf.Tasks.DestroyNico
	// A fresh host needs no preinstalled cluster: MicroK8s is installed when
	// absent, and NICo's prerequisites install DPF (NICO_SKIP_DPF is unset).
	assert.Assert(t, *deploy.DeployNicoMicrok8s.InstallIfMissing)
	_, skipDPF := deploy.DeployNicoPrerequisites.Environment["NICO_SKIP_DPF"]
	assert.Assert(t, !skipDPF, "the DPF example must let deploy-nico-prerequisites install DPF")
	assert.Assert(t, *deploy.CheckoutNicoSource.Skip, "the DPF example uses an existing NICo checkout")
	assert.Assert(t, *deploy.BuildNicoImages.DPF.Enabled)
	assert.Assert(t, *deploy.PrepareNicoLabConfig.DPF.Enabled)
	assert.Assert(t, *deploy.PrepareNicoDpf.DPF.Enabled)
	assert.Assert(t, *deploy.DeployNicoPrerequisites.DPF.Enabled)
	assert.Assert(t, !*deploy.ExerciseNicoMachineFlow.RegisterOnly)
	assert.Equal(t, deploy.InstallNicoVmPrereqs.LocalVMBinaryPath, "")
	assert.Equal(t, deploy.InstallNicoVmPrereqs.RemoteVMBinaryPath, "")
	assert.Equal(t, deploy.InstallNicoVmPrereqs.RemoteVMSourcePath, "")

	assert.DeepEqual(t, workflowTaskNames(conf.Workflows["deploy-nico-dpf"]), []string{"deploy-nico"})
	assert.DeepEqual(t, workflowTaskNames(conf.Workflows["destroy-nico-dpf"]), []string{"destroy-nico"})
	// With the DPF and VM lifecycles selected, deploy-nico runs
	// install-nico-vm-prereqs and prepare-nico-dpf before
	// deploy-nico-prerequisites (and so before deploy-nico-core), then
	// deploy-nico-vms, exercise-nico-machine-flow, and finally diagnose-nico.
	assert.Assert(t, *deploy.DPFLifecycle.Enabled)
	assert.Assert(t, *deploy.VMLifecycle)
	assert.Assert(t, !*deploy.PrepareNicoDpf.Skip && !*deploy.DeployNicoPrerequisites.Skip)
	assert.Assert(t, !*deploy.DeployNicoVms.Skip && !*deploy.ExerciseNicoMachineFlow.Skip && !*deploy.DiagnoseNico.Skip)
	// With the DPF lifecycle selected, destroy-nico removes the modeled VM
	// stack after destroy-nico-prerequisites.
	assert.Assert(t, *destroy.DPFLifecycle.Enabled)
	assert.Assert(t, *destroy.VMLifecycle)
	// Cleanup retains MicroK8s, the registry, and the installed VM runtime.
	assert.Assert(t, *destroy.DestroyNicoMicrok8s.Skip)
	assert.Assert(t, *destroy.DestroyNicoRegistry.Skip)
	assert.Assert(t, *destroy.UninstallNicoVmPrereqs.Skip)
	assert.Assert(t, *destroy.DestroyNicoLab.Skip)
}
