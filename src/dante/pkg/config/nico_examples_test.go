// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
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
		if filename != "dante-destroy-nico-microk8s-spark.yaml" {
			assert.Equal(t, conf.Tasks.ExportNicoKubeconfig.OutputPath, "kubeconfig/nico-microk8s-spark.yaml")
		}
	}
}
