// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

func TestCanonicalNicoMicrok8sExamples(t *testing.T) {
	examplesDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "docs", "examples", "dsx"))
	expected := map[string]string{
		"dante-deploy-nico-microk8s.yaml":  "deploy-nico-microk8s",
		"dante-destroy-nico-microk8s.yaml": "destroy-nico-microk8s",
		"dante-nico-microk8s.yaml":         "deploy-and-destroy-nico-microk8s",
	}

	var nicoYAMLs []string
	entries, err := os.ReadDir(examplesDir)
	assert.NilError(t, err)
	for _, entry := range entries {
		if !entry.IsDir() && strings.Contains(entry.Name(), "nico") && strings.HasSuffix(entry.Name(), ".yaml") {
			nicoYAMLs = append(nicoYAMLs, entry.Name())
		}
	}
	sort.Strings(nicoYAMLs)
	assert.DeepEqual(t, nicoYAMLs, []string{
		"dante-deploy-nico-microk8s.yaml",
		"dante-destroy-nico-microk8s.yaml",
		"dante-nico-dpf.yaml",
		"dante-nico-full-stack.yaml",
		"dante-nico-microk8s.yaml",
	})

	for filename, workflow := range expected {
		conf, err := LoadWorkflowConfig(filepath.Join(examplesDir, filename))
		assert.NilError(t, err, filename)
		assert.Assert(t, conf.Workflows[workflow] != nil, "%s must define %s", filename, workflow)
		taskNames := make([]string, 0, len(conf.Workflows[workflow]))
		for _, invocation := range conf.Workflows[workflow] {
			taskNames = append(taskNames, invocation.Name)
		}
		deploy := conf.Tasks.DeployNico
		destroy := conf.Tasks.DestroyNico
		switch filename {
		case "dante-destroy-nico-microk8s.yaml":
			assert.DeepEqual(t, taskNames, []string{"destroy-mock-aifactory-data", "destroy-nico"})
		default:
			assert.Equal(t, deploy.ExportNicoKubeconfig.OutputPath, "kubeconfig/nico-microk8s.yaml")
			assert.Assert(t, deploy.BuildNicoImages.IncludeMachineATron != nil && !*deploy.BuildNicoImages.IncludeMachineATron)
			// The non-DPF managed-host VM lab ran the NVUE DPU shim, which
			// DANTE no longer ships, so these profiles deploy only the control
			// plane. dante-nico-dpf.yaml carries the modeled VM lab.
			assert.Equal(t, deploy.ClusterBackend, "microk8s")
			assert.Assert(t, !*deploy.VMLifecycle, "%s must not select the removed non-DPF VM lab", filename)
			assert.Assert(t, !*deploy.DPFLifecycle.Enabled, "%s is the non-DPF profile", filename)
			assert.Equal(t, deploy.DeployNicoVms.WorkingDirectory, "", "%s must not configure deploy-nico-vms", filename)
			deployIndex := slices.Index(taskNames, "deploy-nico")
			populateIndex := slices.Index(taskNames, "populate-mock-aifactory-data")
			assert.Assert(t, deployIndex >= 0 && populateIndex == deployIndex+1,
				"%s must populate mock data after deploy-nico", filename)
		}
		if filename != "dante-deploy-nico-microk8s.yaml" {
			// The control-plane-only profile has no VM lab to tear down.
			assert.Equal(t, destroy.ClusterBackend, "microk8s")
			assert.Assert(t, !*destroy.VMLifecycle, "%s must not select the removed non-DPF VM lab", filename)
			assert.Assert(t, !*destroy.DPFLifecycle.Enabled, "%s is the non-DPF profile", filename)
			assert.Equal(t, conf.GetTaskControlConfig("destroy-nico").RunWhen, tasks.RunWhen(tasks.RunWhenAlways))
			// Mock data lives in the NICo databases that destroy-nico removes.
			destroyMockIndex := slices.Index(taskNames, "destroy-mock-aifactory-data")
			destroyIndex := slices.Index(taskNames, "destroy-nico")
			assert.Assert(t, destroyMockIndex >= 0 && destroyIndex == destroyMockIndex+1,
				"%s must destroy mock data before destroy-nico", filename)
			assert.Equal(t, destroy.DestroyNicoVms.WorkingDirectory, "", "%s must not configure destroy-nico-vms", filename)
			assert.Assert(t, !*destroy.DestroyNicoRegistry.Skip)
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
	assert.Assert(t, *deploy.DeployNicoVms.DPF.Enabled)
	assert.Assert(t, *deploy.ExerciseNicoMachineFlow.DPF.Enabled)
	assert.Assert(t, !*deploy.ExerciseNicoMachineFlow.RegisterOnly)
	assert.Assert(t, *destroy.DestroyNicoVms.DPF.Enabled)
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
