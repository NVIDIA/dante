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
	})

	for filename, workflow := range expected {
		conf, err := LoadWorkflowConfig(filepath.Join(examplesDir, filename))
		assert.NilError(t, err, filename)
		assert.Assert(t, conf.Workflows[workflow] != nil, "%s must define %s", filename, workflow)
		taskNames := make([]string, 0, len(conf.Workflows[workflow]))
		for _, invocation := range conf.Workflows[workflow] {
			taskNames = append(taskNames, invocation.Name)
		}
		if filename != "dante-destroy-nico-microk8s-spark.yaml" {
			assert.Equal(t, conf.Tasks.ExportNicoKubeconfig.OutputPath, "kubeconfig/nico-microk8s-spark.yaml")
			assert.Assert(t, conf.Tasks.BuildNicoImages.IncludeMachineATron != nil && *conf.Tasks.BuildNicoImages.IncludeMachineATron)
			assert.Equal(t, conf.Tasks.NicoAddMachineATronInstance.Instances, 10)
			assert.Equal(t, conf.Tasks.NicoAddMachineATronInstance.Namespace, "nico-mat")
			siteAgentIndex := slices.Index(taskNames, "deploy-nico-site-agent")
			machineATronIndex := slices.Index(taskNames, "nico-add-machine-a-tron-instance")
			populateIndex := slices.Index(taskNames, "populate-mock-aifactory-data")
			assert.Assert(t, siteAgentIndex >= 0 && machineATronIndex == siteAgentIndex+1, "%s must add machine-a-tron after site-agent", filename)
			assert.Assert(t, populateIndex == machineATronIndex+1, "%s must populate mock data after machine-a-tron", filename)
		} else {
			assert.Equal(t, slices.Index(taskNames, "nico-add-machine-a-tron-instance"), -1)
		}
		if filename != "dante-deploy-nico-microk8s-spark.yaml" {
			openAPIIndex := slices.Index(taskNames, "destroy-nico-openapi")
			machineATronDestroyIndex := slices.Index(taskNames, "destroy-nico-machine-a-tron")
			siteAgentDestroyIndex := slices.Index(taskNames, "destroy-nico-site-agent")
			coreDestroyIndex := slices.Index(taskNames, "destroy-nico-core")
			clusterStateDestroyIndex := slices.Index(taskNames, "destroy-nico-cluster-state")
			labDestroyIndex := slices.Index(taskNames, "destroy-nico-lab")
			assert.Assert(t, openAPIIndex >= 0 && machineATronDestroyIndex == openAPIIndex+1,
				"%s must clean Machine-a-Tron immediately after OpenAPI", filename)
			assert.Assert(t, siteAgentDestroyIndex == machineATronDestroyIndex+1,
				"%s must clean Machine-a-Tron before destroying NICo services", filename)
			assert.Assert(t, coreDestroyIndex >= 0 && clusterStateDestroyIndex == coreDestroyIndex+1,
				"%s must deep-clean NICo cluster state immediately after Core", filename)
			assert.Assert(t, labDestroyIndex == clusterStateDestroyIndex+1,
				"%s must deep-clean NICo cluster state before host artifacts", filename)
			assert.Equal(t, slices.Index(taskNames, "destroy-mock-aifactory-data"), -1)
			assert.Equal(t, slices.Index(taskNames, "destroy-nico-prerequisites"), -1)
			assert.Assert(t, conf.Tasks.DestroyNicoMachineATron.Confirm != nil && *conf.Tasks.DestroyNicoMachineATron.Confirm)
			assert.Assert(t, conf.Tasks.DestroyNicoMachineATron.DeleteNamespace != nil && *conf.Tasks.DestroyNicoMachineATron.DeleteNamespace)
			assert.Assert(t, conf.Tasks.DestroyNicoClusterState.Confirm != nil && *conf.Tasks.DestroyNicoClusterState.Confirm)
			assert.Equal(t, conf.Tasks.DestroyNicoClusterState.WaitTimeoutSeconds, 600)
		}
	}
}
