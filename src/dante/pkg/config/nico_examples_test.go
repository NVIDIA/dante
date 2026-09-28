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
		"dante-nico-vms.yaml":              "deploy-and-destroy-nico-vms",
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
		"dante-nico-microk8s.yaml",
		"dante-nico-vms.yaml",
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
		case "dante-nico-vms.yaml":
			assert.Equal(t, conf.Global.BlockOnExit, "always")
			assert.Assert(t, conf.Global.Visualizer.Enabled != nil && *conf.Global.Visualizer.Enabled)
			// A VM-lifecycle-flavored full deploy: only the VM lifecycle is
			// selected among the optional lifecycles.
			assert.DeepEqual(t, taskNames, []string{"deploy-nico", "destroy-nico"})
			assert.Assert(t, *deploy.VMLifecycle)
			assert.Assert(t, !*deploy.DPFLifecycle.Enabled)
			assert.Assert(t, !*deploy.MachineATronLifecycle.Enabled)
			assert.Assert(t, *destroy.VMLifecycle)
			assert.Assert(t, !*destroy.DPFLifecycle.Enabled)
			assert.Assert(t, !*destroy.MachineATronLifecycle.Enabled)
			assert.Equal(t, deploy.InstallNicoVmPrereqs.WorkingDirectory, "/home/ubuntu/nico/vm")
			assert.Equal(t, deploy.DeployNicoVms.WorkingDirectory, "/home/ubuntu/nico/vm")
			assert.Equal(t, deploy.DeployNicoVms.Machines, 3)
			assert.Equal(t, deploy.DeployNicoVms.ForceInject, 1)
			assert.Equal(t, deploy.ExerciseNicoMachineFlow.WorkingDirectory, "/home/ubuntu/nico/vm")
			assert.Equal(t, deploy.ExerciseNicoMachineFlow.SiteName, "nico-local-dns-lab")
			assert.Equal(t, destroy.DeregisterNicoMachines.SourcePath, "/home/ubuntu/nico/infra-controller")
			assert.Equal(t, destroy.DeregisterNicoMachines.SiteName, "nico-local-dns-lab")
			assert.Assert(t, destroy.DeregisterNicoMachines.DeregisterAll != nil && *destroy.DeregisterNicoMachines.DeregisterAll)
			assert.Equal(t, destroy.DestroyNicoVms.WorkingDirectory, "/home/ubuntu/nico/vm")
			assert.Assert(t, destroy.DestroyNicoVms.RemoveVMDir != nil && !*destroy.DestroyNicoVms.RemoveVMDir)
			assert.Equal(t, destroy.UninstallNicoVmPrereqs.WorkingDirectory, "/home/ubuntu/nico/vm")
			assert.Assert(t, destroy.UninstallNicoVmPrereqs.RemoveVMDir != nil && !*destroy.UninstallNicoVmPrereqs.RemoveVMDir)
		case "dante-destroy-nico-microk8s.yaml":
			// The destroy-only workflow must not touch machine-a-tron.
			assert.Assert(t, !*destroy.MachineATronLifecycle.Enabled)
			assert.DeepEqual(t, taskNames, []string{"destroy-mock-aifactory-data", "destroy-nico"})
		default:
			assert.Equal(t, deploy.ExportNicoKubeconfig.OutputPath, "kubeconfig/nico-microk8s.yaml")
			assert.Assert(t, deploy.BuildNicoImages.IncludeMachineATron != nil && !*deploy.BuildNicoImages.IncludeMachineATron)
			// deploy-nico installs VM prerequisites, deploys the VMs, and
			// exercises the full Machine lifecycle after site-agent only when
			// the VM lifecycle is selected without DPF (DPF moves the VM
			// prerequisites ahead of prepare-nico-dpf).
			assert.Equal(t, deploy.ClusterBackend, "microk8s")
			assert.Assert(t, *deploy.VMLifecycle, "%s must run the VM lifecycle", filename)
			assert.Assert(t, !*deploy.DPFLifecycle.Enabled, "%s must install VM prerequisites after site-agent", filename)
			assert.Assert(t, !*deploy.ExerciseNicoMachineFlow.Skip && !*deploy.ExerciseNicoMachineFlow.RegisterOnly,
				"%s must exercise the full Machine lifecycle after deploying VMs", filename)
			deployIndex := slices.Index(taskNames, "deploy-nico")
			populateIndex := slices.Index(taskNames, "populate-mock-aifactory-data")
			assert.Assert(t, deployIndex >= 0 && populateIndex == deployIndex+1,
				"%s must populate mock data after the VM lifecycle", filename)
			assert.Equal(t, deploy.InstallNicoVmPrereqs.WorkingDirectory, "/home/username1/nico/vm")
			assert.Equal(t, deploy.DeployNicoVms.WorkingDirectory, "/home/username1/nico/vm")
			assert.Equal(t, deploy.DeployNicoVms.InfraControllerPath, "/home/username1/nico/infra-controller-fork-dante-lab")
			assert.Equal(t, deploy.DeployNicoVms.KubeconfigPath, "/home/username1/.kube/config")
			assert.Equal(t, deploy.DeployNicoVms.Machines, 3)
			assert.Equal(t, deploy.DeployNicoVms.ForceInject, 1)
		}
		if filename != "dante-deploy-nico-microk8s.yaml" && filename != "dante-nico-vms.yaml" {
			// destroy-nico deregisters VM-backed Machines immediately after
			// OpenAPI, destroys the VM lab before the NICo services, and
			// uninstalls VM prerequisites after registry cleanup (just before
			// analysis) only when the VM lifecycle is selected without DPF.
			assert.Equal(t, destroy.ClusterBackend, "microk8s")
			assert.Assert(t, *destroy.VMLifecycle, "%s must tear down the VM lifecycle", filename)
			assert.Assert(t, !*destroy.DPFLifecycle.Enabled, "%s must destroy VM networking before NICo services", filename)
			assert.Equal(t, conf.GetTaskControlConfig("destroy-nico").RunWhen, tasks.RunWhen(tasks.RunWhenAlways))
			// Mock data lives in the NICo databases that destroy-nico removes.
			destroyMockIndex := slices.Index(taskNames, "destroy-mock-aifactory-data")
			destroyIndex := slices.Index(taskNames, "destroy-nico")
			assert.Assert(t, destroyMockIndex >= 0 && destroyIndex == destroyMockIndex+1,
				"%s must destroy mock data before destroy-nico", filename)
			assert.Equal(t, destroy.DestroyNicoVms.WorkingDirectory, "/home/username1/nico/vm")
			assert.Equal(t, destroy.DestroyNicoVms.KubeconfigPath, "/home/username1/.kube/config")
			assert.Assert(t, destroy.DestroyNicoVms.RemoveVMDir != nil && !*destroy.DestroyNicoVms.RemoveVMDir)
			assert.Equal(t, destroy.UninstallNicoVmPrereqs.WorkingDirectory, "/home/username1/nico/vm")
			assert.Assert(t, destroy.UninstallNicoVmPrereqs.RemoveVMDir != nil && !*destroy.UninstallNicoVmPrereqs.RemoveVMDir)
			assert.Assert(t, !*destroy.DestroyNicoRegistry.Skip && !*destroy.UninstallNicoVmPrereqs.Skip)
		}
	}
}

func TestNicoDPFExampleUsesExistingMicrok8s(t *testing.T) {
	conf, err := LoadWorkflowConfig(filepath.Join("..", "..", "..", "..", "docs", "examples", "dsx", "dante-nico-dpf.yaml"))
	assert.NilError(t, err)
	assert.Equal(t, conf.Global.BlockOnExit, "always")
	assert.Assert(t, *conf.Global.Visualizer.Enabled)
	deploy := conf.Tasks.DeployNico
	destroy := conf.Tasks.DestroyNico
	assert.Assert(t, !*deploy.DeployNicoMicrok8s.InstallIfMissing)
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
	assert.Assert(t, !*deploy.MachineATronLifecycle.Enabled)
	// With the DPF lifecycle selected, destroy-nico removes the modeled VM
	// stack after destroy-nico-prerequisites.
	assert.Assert(t, *destroy.DPFLifecycle.Enabled)
	assert.Assert(t, *destroy.VMLifecycle)
	assert.Assert(t, !*destroy.MachineATronLifecycle.Enabled)
	// Cleanup retains MicroK8s, the registry, and the installed VM runtime.
	assert.Assert(t, *destroy.DestroyNicoMicrok8s.Skip)
	assert.Assert(t, *destroy.DestroyNicoRegistry.Skip)
	assert.Assert(t, *destroy.UninstallNicoVmPrereqs.Skip)
	assert.Assert(t, *destroy.DestroyNicoLab.Skip)
}
