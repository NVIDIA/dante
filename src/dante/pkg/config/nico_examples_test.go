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

func TestCanonicalNicoMicrok8sSparkExamples(t *testing.T) {
	examplesDir := filepath.Clean(filepath.Join("..", "..", "..", "..", "docs", "examples", "dsx"))
	expected := map[string]string{
		"dante-deploy-nico-microk8s-spark.yaml":  "deploy-nico-microk8s-spark",
		"dante-destroy-nico-microk8s-spark.yaml": "destroy-nico-microk8s-spark",
		"dante-nico-microk8s-spark.yaml":         "deploy-and-destroy-nico-microk8s-spark",
		"dante-nico-vms.yaml":                    "deploy-and-destroy-nico-vms",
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
		"dante-deploy-nico-microk8s-spark.yaml",
		"dante-destroy-nico-microk8s-spark.yaml",
		"dante-nico-microk8s-spark.yaml",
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
			assert.Equal(t, conf.Tasks.DestroyNicoVms.WorkingDirectory, "/home/ubuntu/nico/vm")
			assert.Equal(t, conf.Tasks.UninstallNicoVmPrereqs.WorkingDirectory, "/home/ubuntu/nico/vm")
			for _, individualWorkflow := range []string{
				"install-nico-vm-prereqs",
				"deploy-nico-vms",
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
				"destroy-nico-vms",
				"uninstall-nico-vm-prereqs",
			})
		case "dante-destroy-nico-microk8s-spark.yaml":
			assert.Equal(t, slices.Index(taskNames, "nico-add-machine-a-tron-instance"), -1)
		default:
			assert.Equal(t, conf.Tasks.ExportNicoKubeconfig.OutputPath, "kubeconfig/nico-microk8s-spark.yaml")
			assert.Assert(t, conf.Tasks.BuildNicoImages.IncludeMachineATron != nil && *conf.Tasks.BuildNicoImages.IncludeMachineATron)
			assert.Equal(t, conf.Tasks.NicoAddMachineATronInstance.Instances, 10)
			assert.Equal(t, conf.Tasks.NicoAddMachineATronInstance.Namespace, "nico-mat")
			siteAgentIndex := slices.Index(taskNames, "deploy-nico-site-agent")
			machineATronIndex := slices.Index(taskNames, "nico-add-machine-a-tron-instance")
			populateIndex := slices.Index(taskNames, "populate-mock-aifactory-data")
			assert.Assert(t, siteAgentIndex >= 0 && machineATronIndex == siteAgentIndex+1, "%s must add machine-a-tron after site-agent", filename)
			assert.Assert(t, populateIndex == machineATronIndex+1, "%s must populate mock data after machine-a-tron", filename)
		}
		if filename != "dante-deploy-nico-microk8s-spark.yaml" && filename != "dante-nico-vms.yaml" {
			openAPIIndex := slices.Index(taskNames, "destroy-nico-openapi")
			machineATronDestroyIndex := slices.Index(taskNames, "destroy-nico-machine-a-tron")
			siteAgentDestroyIndex := slices.Index(taskNames, "destroy-nico-site-agent")
			assert.Assert(t, openAPIIndex >= 0 && machineATronDestroyIndex == openAPIIndex+1,
				"%s must clean Machine-a-Tron immediately after OpenAPI", filename)
			assert.Assert(t, siteAgentDestroyIndex == machineATronDestroyIndex+1,
				"%s must clean Machine-a-Tron before destroying NICo services", filename)
			destroyConf := conf.Tasks.DestroyNicoMachineATron
			assert.Equal(t, destroyConf.Namespace, "nico-mat")
			assert.Assert(t, destroyConf.Confirm != nil && *destroyConf.Confirm)
			assert.Assert(t, destroyConf.DeleteNamespace != nil && *destroyConf.DeleteNamespace)
			assert.Assert(t, destroyConf.ForceCleanupWithoutRelease != nil && !*destroyConf.ForceCleanupWithoutRelease)
			assert.Assert(t, destroyConf.KeepDatabase != nil && !*destroyConf.KeepDatabase)
			assert.Assert(t, destroyConf.KeepNicoCoreConfig != nil && !*destroyConf.KeepNicoCoreConfig)
			assert.Assert(t, destroyConf.KeepVaultCredential != nil && !*destroyConf.KeepVaultCredential)
			assert.Assert(t, destroyConf.KeepDPFCustomResources != nil && !*destroyConf.KeepDPFCustomResources)
		}
	}
}
