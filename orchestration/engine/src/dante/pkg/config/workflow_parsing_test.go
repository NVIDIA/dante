// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"gotest.tools/v3/assert"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkflowEnvConfigLayer(t *testing.T) {
	testYaml := `
clients:
  ssh:
    ssh_key_path: ""
`
	// Test 1-layer deep for the env config - horde should be picked up
	t.Setenv("DANTE_SSH_SSHKEYPATH", "~/.ssh/id_rsa")
	conf := createConfig(t, testYaml)
	assert.Equal(t, conf.SSH.SSHKeyPath, "~/.ssh/id_rsa")
}

func TestExplicitEnvOverridesDryRunFields(t *testing.T) {
	testYaml := `
global:
  exec_mode: "standard"
  block_on_exit: "always"
tofu:
  iac_directory: "/iac"
`
	t.Setenv("DANTE_GLOBAL_EXECUTIONMODE", "dry-run")
	t.Setenv("DANTE_GLOBAL_BLOCKONEXIT", "never")
	t.Setenv("DANTE_TOFU_IACDIRECTORY", "/tmp/dante-iac")

	conf := createConfig(t, testYaml)
	assert.Equal(t, conf.Global.ExecutionMode, "dry-run")
	assert.Equal(t, conf.Global.BlockOnExit, "never")
	assert.Equal(t, conf.Tofu.IACDirectory, "/tmp/dante-iac")
}

func TestWorkflowConfigAcceptsCommaSeparatedWorkflowTasks(t *testing.T) {
	testYaml := `
workflows:
  example: dummy, sleep, dummy, example, sleep
`
	conf := createConfig(t, testYaml)

	assert.DeepEqual(t, workflowTaskNames(conf.Workflows["example"]), []string{
		"dummy",
		"sleep",
		"dummy",
		"example",
		"sleep",
	})
}

func TestWorkflowConfigAcceptsScalarWorkflowTaskList(t *testing.T) {
	testYaml := `
workflows:
  example: [dummy, sleep, dummy]
`
	conf := createConfig(t, testYaml)

	assert.DeepEqual(t, workflowTaskNames(conf.Workflows["example"]), []string{
		"dummy",
		"sleep",
		"dummy",
	})
}

func TestWorkflowConfigStillAcceptsNamedWorkflowTaskObjects(t *testing.T) {
	testYaml := `
workflows:
  example:
    - name: dummy
    - name: sleep
`
	conf := createConfig(t, testYaml)

	assert.DeepEqual(t, workflowTaskNames(conf.Workflows["example"]), []string{
		"dummy",
		"sleep",
	})
}

func TestWorkflowConfigAcceptsTaskInvocationConfigOverrides(t *testing.T) {
	testYaml := `
workflows:
  example:
    - name: dummy
      config:
        custom_value: example
        custom_label: sample
`
	conf := createConfig(t, testYaml)

	invocations := conf.Workflows["example"]
	assert.Equal(t, len(invocations), 1)
	assert.Equal(t, invocations[0].Name, "dummy")
	assert.Equal(t, invocations[0].Config["custom_value"], "example")
	assert.Equal(t, invocations[0].Config["custom_label"], "sample")
}

func TestWorkflowConfigRejectsEmptyScalarWorkflowTasks(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{
			name: "empty string",
			yaml: `
workflows:
  smoke: ""
`,
		},
		{
			name: "null",
			yaml: `
workflows:
  smoke:
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := createInvalidConfig(t, tc.yaml)
			assert.ErrorContains(t, err, `workflow "smoke": workflow must include at least one task`)
		})
	}
}

func TestResolveRelativePathsPreservesAbsoluteKubeconfigPath(t *testing.T) {
	testYaml := `
k8s:
  kubeconfig_path: "/Users/example/.kube/config"
`
	conf := createConfig(t, testYaml)
	assert.Equal(t, conf.K8s.KubeConfigPath, "/Users/example/.kube/config")
}

func TestResolveRelativePathsExpandsHomeKubeconfigPath(t *testing.T) {
	home, err := os.UserHomeDir()
	assert.NilError(t, err)

	testYaml := `
k8s:
  kubeconfig_path: "~/.kube/config"
`
	conf := createConfig(t, testYaml)
	assert.Equal(t, conf.K8s.KubeConfigPath, filepath.Join(home, ".kube", "config"))
}

func TestResolveRelativePathsResolvesTofuIACDirectory(t *testing.T) {
	tmp := t.TempDir()
	fp := filepath.Join(tmp, "dante.yaml")
	err := os.WriteFile(fp, []byte(`
tofu:
  iac_directory: "iac"
`), 0400)
	assert.NilError(t, err)

	conf, err := LoadWorkflowConfig(fp)
	assert.NilError(t, err)
	assert.Equal(t, conf.Tofu.IACDirectory, filepath.Join(tmp, "iac"))
}
