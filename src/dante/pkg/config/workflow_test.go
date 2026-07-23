// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/nvidia/dante/src/dante/tasks"
)

func createConfig(t *testing.T, c string) tasks.WorkflowConfig {
	tmp, err := os.MkdirTemp("/tmp", "dante-*")
	assert.NilError(t, err)

	fp := filepath.Join(tmp, "test.yaml")
	err = os.WriteFile(fp, []byte(c), 0400)
	assert.NilError(t, err)

	conf, err := LoadWorkflowConfig(fp)
	assert.NilError(t, err)

	return conf
}

func createInvalidConfig(t *testing.T, c string) error {
	tmp := t.TempDir()
	fp := filepath.Join(tmp, "test.yaml")
	err := os.WriteFile(fp, []byte(c), 0400)
	assert.NilError(t, err)

	_, err = LoadWorkflowConfig(fp)
	return err
}

func workflowTaskNames(invocations []tasks.TaskInvocation) []string {
	names := make([]string, 0, len(invocations))
	for _, invocation := range invocations {
		names = append(names, invocation.Name)
	}
	return names
}

func TestWorkflowEnvConfig(t *testing.T) {
	testYaml := `
tasks:
    deploy_gxcache:
        version: ""
`
	t.Setenv("DANTE_TASKS_DEPLOYGXCACHE_VERSION", "1.8.1")
	conf := createConfig(t, testYaml)
	assert.Equal(t, conf.Tasks.DeployGxcache.Version, "1.8.1")
}

func TestWorkflowEnvConfigLayer(t *testing.T) {
	testYaml := `
clients:
  ssh:
    ssh_key_path: ""
`
	// Test 1-layer deep for the env config - horde should be picked up
	os.Setenv("DANTE_SSH_SSHKEYPATH", "~/.ssh/id_rsa")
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

func TestTaskControlConfigBasics(t *testing.T) {
	testYaml := `
tasks:
    deploy_gxcache:
        skip: true
`
	conf := createConfig(t, testYaml)
	cc := conf.GetTaskControlConfig("deploy_gxcache")
	assert.Assert(t, cc.Skip)
	assert.Assert(t, cc.MaxRetries == 1)
	assert.Assert(t, cc.MinSuccesses == 1)
}

func TestWorkflowConfigAcceptsCommaSeparatedWorkflowTasks(t *testing.T) {
	testYaml := `
workflows:
  deploy-nemoclaw: deploy-openshell, deploy-ollama, connect-nemoclaw-vm, deploy-nemoclaw, validate-nemoclaw
`
	conf := createConfig(t, testYaml)

	assert.DeepEqual(t, workflowTaskNames(conf.Workflows["deploy-nemoclaw"]), []string{
		"deploy-openshell",
		"deploy-ollama",
		"connect-nemoclaw-vm",
		"deploy-nemoclaw",
		"validate-nemoclaw",
	})
}

func TestWorkflowConfigAcceptsScalarWorkflowTaskList(t *testing.T) {
	testYaml := `
workflows:
  deploy-nemoclaw: [deploy-openshell, deploy-ollama, connect-nemoclaw-vm]
`
	conf := createConfig(t, testYaml)

	assert.DeepEqual(t, workflowTaskNames(conf.Workflows["deploy-nemoclaw"]), []string{
		"deploy-openshell",
		"deploy-ollama",
		"connect-nemoclaw-vm",
	})
}

func TestWorkflowConfigStillAcceptsNamedWorkflowTaskObjects(t *testing.T) {
	testYaml := `
workflows:
  deploy-nemoclaw:
    - name: deploy-openshell
    - name: deploy-ollama
`
	conf := createConfig(t, testYaml)

	assert.DeepEqual(t, workflowTaskNames(conf.Workflows["deploy-nemoclaw"]), []string{
		"deploy-openshell",
		"deploy-ollama",
	})
}

func TestWorkflowConfigAcceptsTaskInvocationConfigOverrides(t *testing.T) {
	testYaml := `
workflows:
  deploy-nemoclaw:
    - name: deploy-nemoclaw
      config:
        inference_provider: vllm
        inference_model: nvidia/Qwen3.6-35B-A3B-NVFP4
`
	conf := createConfig(t, testYaml)

	invocations := conf.Workflows["deploy-nemoclaw"]
	assert.Equal(t, len(invocations), 1)
	assert.Equal(t, invocations[0].Name, "deploy-nemoclaw")
	assert.Equal(t, invocations[0].Config["inference_provider"], "vllm")
	assert.Equal(t, invocations[0].Config["inference_model"], "nvidia/Qwen3.6-35B-A3B-NVFP4")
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

// TestResolveRelativePathsResolvesTofuIACDirectory protects workspace-relative IAC paths used by local Go runs.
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
