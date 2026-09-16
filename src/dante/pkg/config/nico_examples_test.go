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
		switch filename {
		case "dante-nico-vms.yaml":
			assert.Equal(t, conf.Global.BlockOnExit, "always")
			assert.Assert(t, conf.Global.Visualizer.Enabled != nil && *conf.Global.Visualizer.Enabled)
			assert.Equal(t, conf.Tasks.InstallNicoVmPrereqs.WorkingDirectory, "/home/ubuntu/nico/vm")
			assert.Equal(t, conf.Tasks.DeployNicoVms.WorkingDirectory, "/home/ubuntu/nico/vm")
			assert.Equal(t, conf.Tasks.DeployNicoVms.Machines, 3)
			assert.Equal(t, conf.Tasks.DeployNicoVms.ForceInject, 1)
			assert.Equal(t, conf.Tasks.ExerciseNicoMachineFlow.WorkingDirectory, "/home/ubuntu/nico/vm")
			assert.Equal(t, conf.Tasks.ExerciseNicoMachineFlow.SiteName, "nico-local-dns-lab")
			assert.Equal(t, conf.Tasks.DeregisterNicoMachines.SourcePath, "/home/ubuntu/nico/infra-controller")
			assert.Equal(t, conf.Tasks.DeregisterNicoMachines.SiteName, "nico-local-dns-lab")
			assert.Assert(t, conf.Tasks.DeregisterNicoMachines.DeregisterAll != nil && *conf.Tasks.DeregisterNicoMachines.DeregisterAll)
			assert.Equal(t, conf.Tasks.DestroyNicoVms.WorkingDirectory, "/home/ubuntu/nico/vm")
			assert.Assert(t, conf.Tasks.DestroyNicoVms.RemoveVMDir != nil && !*conf.Tasks.DestroyNicoVms.RemoveVMDir)
			assert.Equal(t, conf.Tasks.UninstallNicoVmPrereqs.WorkingDirectory, "/home/ubuntu/nico/vm")
			assert.Assert(t, conf.Tasks.UninstallNicoVmPrereqs.RemoveVMDir != nil && !*conf.Tasks.UninstallNicoVmPrereqs.RemoveVMDir)
			for _, individualWorkflow := range []string{
				"install-nico-vm-prereqs",
				"deploy-nico-vms",
				"exercise-nico-machine-flow",
				"deregister-nico-machines",
				"destroy-nico-vms",
				"uninstall-nico-vm-prereqs",
			} {
				invocations := conf.Workflows[individualWorkflow]
				assert.Assert(t, invocations != nil, "%s must define %s", filename, individualWorkflow)
				assert.Equal(t, len(invocations), 1)
				assert.Equal(t, invocations[0].Name, individualWorkflow)
			}
			assert.DeepEqual(t, taskNames, []string{
				"install-nico-vm-prereqs",
				"deploy-nico-vms",
				"exercise-nico-machine-flow",
				"deregister-nico-machines",
				"destroy-nico-vms",
				"uninstall-nico-vm-prereqs",
			})
		case "dante-destroy-nico-microk8s.yaml":
			assert.Equal(t, slices.Index(taskNames, "nico-add-machine-a-tron-instance"), -1)
		default:
			assert.Equal(t, conf.Tasks.ExportNicoKubeconfig.OutputPath, "kubeconfig/nico-microk8s.yaml")
			assert.Assert(t, conf.Tasks.BuildNicoImages.IncludeMachineATron != nil && *conf.Tasks.BuildNicoImages.IncludeMachineATron)
			assert.Equal(t, conf.Tasks.NicoAddMachineATronInstance.Instances, 10)
			assert.Equal(t, conf.Tasks.NicoAddMachineATronInstance.Namespace, "nico-mat")
			siteAgentIndex := slices.Index(taskNames, "deploy-nico-site-agent")
			installVMPrereqsIndex := slices.Index(taskNames, "install-nico-vm-prereqs")
			deployVMsIndex := slices.Index(taskNames, "deploy-nico-vms")
			exerciseMachineFlowIndex := slices.Index(taskNames, "exercise-nico-machine-flow")
			machineATronIndex := slices.Index(taskNames, "nico-add-machine-a-tron-instance")
			populateIndex := slices.Index(taskNames, "populate-mock-aifactory-data")
			assert.Assert(t, siteAgentIndex >= 0 && installVMPrereqsIndex == siteAgentIndex+1,
				"%s must install VM prerequisites after site-agent", filename)
			assert.Assert(t, deployVMsIndex == installVMPrereqsIndex+1,
				"%s must deploy VMs after installing their prerequisites", filename)
			assert.Assert(t, exerciseMachineFlowIndex == deployVMsIndex+1,
				"%s must exercise the full Machine lifecycle after deploying VMs", filename)
			assert.Assert(t, machineATronIndex == exerciseMachineFlowIndex+1,
				"%s must add machine-a-tron after the VM lifecycle", filename)
			assert.Assert(t, populateIndex == machineATronIndex+1, "%s must populate mock data after machine-a-tron", filename)
			assert.Equal(t, conf.Tasks.InstallNicoVmPrereqs.WorkingDirectory, "/home/username1/nico/vm")
			assert.Equal(t, conf.Tasks.DeployNicoVms.WorkingDirectory, "/home/username1/nico/vm")
			assert.Equal(t, conf.Tasks.DeployNicoVms.InfraControllerPath, "/home/username1/nico/infra-controller-fork-dante-lab")
			assert.Equal(t, conf.Tasks.DeployNicoVms.KubeconfigPath, "/home/username1/.kube/config")
			assert.Equal(t, conf.Tasks.DeployNicoVms.Machines, 3)
			assert.Equal(t, conf.Tasks.DeployNicoVms.ForceInject, 1)
		}
		if filename != "dante-deploy-nico-microk8s.yaml" && filename != "dante-nico-vms.yaml" {
			openAPIIndex := slices.Index(taskNames, "destroy-nico-openapi")
			machineATronDestroyIndex := slices.Index(taskNames, "destroy-nico-machine-a-tron")
			deregisterMachinesIndex := slices.Index(taskNames, "deregister-nico-machines")
			destroyVMsIndex := slices.Index(taskNames, "destroy-nico-vms")
			siteAgentDestroyIndex := slices.Index(taskNames, "destroy-nico-site-agent")
			assert.Assert(t, openAPIIndex >= 0 && machineATronDestroyIndex == openAPIIndex+1,
				"%s must clean Machine-a-Tron immediately after OpenAPI", filename)
			assert.Assert(t, deregisterMachinesIndex == machineATronDestroyIndex+1,
				"%s must deregister VM-backed Machines after cleaning Machine-a-Tron", filename)
			assert.Assert(t, destroyVMsIndex == deregisterMachinesIndex+1,
				"%s must destroy the VM lab after deregistering its Machines", filename)
			assert.Assert(t, siteAgentDestroyIndex == destroyVMsIndex+1,
				"%s must destroy VM networking before NICo services", filename)
			destroyConf := conf.Tasks.DestroyNicoMachineATron
			assert.Equal(t, destroyConf.Namespace, "nico-mat")
			assert.Assert(t, destroyConf.Confirm != nil && *destroyConf.Confirm)
			assert.Assert(t, destroyConf.DeleteNamespace != nil && *destroyConf.DeleteNamespace)
			assert.Assert(t, destroyConf.ForceCleanupWithoutRelease != nil && !*destroyConf.ForceCleanupWithoutRelease)
			assert.Assert(t, destroyConf.KeepDatabase != nil && !*destroyConf.KeepDatabase)
			assert.Assert(t, destroyConf.KeepNicoCoreConfig != nil && !*destroyConf.KeepNicoCoreConfig)
			assert.Assert(t, destroyConf.KeepVaultCredential != nil && !*destroyConf.KeepVaultCredential)
			assert.Assert(t, destroyConf.KeepDPFCustomResources != nil && !*destroyConf.KeepDPFCustomResources)
			assert.Equal(t, conf.Tasks.DestroyNicoVms.WorkingDirectory, "/home/username1/nico/vm")
			assert.Equal(t, conf.Tasks.DestroyNicoVms.KubeconfigPath, "/home/username1/.kube/config")
			assert.Assert(t, conf.Tasks.DestroyNicoVms.RemoveVMDir != nil && !*conf.Tasks.DestroyNicoVms.RemoveVMDir)
			assert.Equal(t, conf.Tasks.UninstallNicoVmPrereqs.WorkingDirectory, "/home/username1/nico/vm")
			assert.Assert(t, conf.Tasks.UninstallNicoVmPrereqs.RemoveVMDir != nil && !*conf.Tasks.UninstallNicoVmPrereqs.RemoveVMDir)
			registryDestroyIndex := slices.Index(taskNames, "destroy-nico-registry")
			uninstallVMPrereqsIndex := slices.Index(taskNames, "uninstall-nico-vm-prereqs")
			analyzeIndex := slices.Index(taskNames, "analyze-nico-run")
			assert.Assert(t, registryDestroyIndex >= 0 && uninstallVMPrereqsIndex == registryDestroyIndex+1,
				"%s must uninstall VM prerequisites after registry cleanup", filename)
			assert.Assert(t, analyzeIndex == uninstallVMPrereqsIndex+1,
				"%s must analyze after VM prerequisite cleanup", filename)
		}
	}
}

func TestNicoDPFExampleUsesExistingMicrok8s(t *testing.T) {
	conf, err := LoadWorkflowConfig(filepath.Join("..", "..", "..", "..", "docs", "examples", "dsx", "dante-nico-dpf.yaml"))
	assert.NilError(t, err)
	assert.Equal(t, conf.Global.BlockOnExit, "always")
	assert.Assert(t, *conf.Global.Visualizer.Enabled)
	assert.Assert(t, !*conf.Tasks.DeployNicoMicrok8s.InstallIfMissing)
	assert.Assert(t, *conf.Tasks.BuildNicoImages.DPF.Enabled)
	assert.Assert(t, *conf.Tasks.PrepareNicoLabConfig.DPF.Enabled)
	assert.Assert(t, *conf.Tasks.PrepareNicoDpf.DPF.Enabled)
	assert.Assert(t, *conf.Tasks.DeployNicoPrerequisites.DPF.Enabled)
	assert.Assert(t, *conf.Tasks.DeployNicoVms.DPF.Enabled)
	assert.Assert(t, *conf.Tasks.ExerciseNicoMachineFlow.DPF.Enabled)
	assert.Assert(t, !*conf.Tasks.ExerciseNicoMachineFlow.RegisterOnly)
	assert.Assert(t, *conf.Tasks.DestroyNicoVms.DPF.Enabled)
	assert.Equal(t, conf.Tasks.InstallNicoVmPrereqs.LocalVMBinaryPath, "")
	assert.Equal(t, conf.Tasks.InstallNicoVmPrereqs.RemoteVMBinaryPath, "")
	assert.Equal(t, conf.Tasks.InstallNicoVmPrereqs.RemoteVMSourcePath, "")
	var deploy, destroy []string
	for _, task := range conf.Workflows["deploy-nico-dpf"] {
		deploy = append(deploy, task.Name)
	}
	for _, task := range conf.Workflows["destroy-nico-dpf"] {
		destroy = append(destroy, task.Name)
	}
	for _, pair := range [][2]string{{"prepare-nico-dpf", "deploy-nico-prerequisites"}, {"deploy-nico-prerequisites", "deploy-nico-core"}, {"deploy-nico-vms", "exercise-nico-machine-flow"}, {"exercise-nico-machine-flow", "diagnose-nico"}} {
		assert.Assert(t, slices.Index(deploy, pair[0]) >= 0 && slices.Index(deploy, pair[0]) < slices.Index(deploy, pair[1]), "%s must precede %s", pair[0], pair[1])
	}
	assert.Assert(t, slices.Index(destroy, "destroy-nico-prerequisites") < slices.Index(destroy, "destroy-nico-vms"))
	assert.Assert(t, !slices.Contains(destroy, "destroy-nico-microk8s"))
	assert.Assert(t, !slices.Contains(deploy, "nico-add-machine-a-tron-instance"))
}
