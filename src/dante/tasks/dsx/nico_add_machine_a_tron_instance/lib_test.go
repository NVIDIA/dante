// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_add_machine_a_tron_instance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/creasty/defaults"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	kubectl "github.com/nvidia/dante/src/dante/pkg/kubectl/types"
	"github.com/nvidia/dante/src/dante/tasks"
	build_nico_images "github.com/nvidia/dante/src/dante/tasks/dsx/build_nico_images/types"
	configure_nico "github.com/nvidia/dante/src/dante/tasks/dsx/configure_nico/types"
	deploy_nico_k3s "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_k3s/types"
	deploy_nico_microk8s "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_microk8s/types"
	task_types "github.com/nvidia/dante/src/dante/tasks/dsx/nico_add_machine_a_tron_instance/types"
	get_kube_config "github.com/nvidia/dante/src/dante/tasks/get_kube_config/types"
	"gotest.tools/v3/assert"
)

func TestConfigDefaultsToTenInstances(t *testing.T) {
	config := task_types.Config{}
	assert.NilError(t, defaults.Set(&config))
	assert.Equal(t, config.Instances, 10)
	assert.Equal(t, config.Mode, "override")
	assert.Assert(t, config.LifecycleHostCount != nil)
	assert.Equal(t, *config.LifecycleHostCount, -1)
	assert.Assert(t, config.LifecycleDPUPerHost != nil)
	assert.Equal(t, *config.LifecycleDPUPerHost, -1)
	assert.Equal(t, config.HelmQPS, 15)
	assert.Equal(t, config.HelmBurstLimit, 30)
}

func TestResolveControlPlaneValuesFileModeDoesNotRequireImageInputs(t *testing.T) {
	task := Task{conf: task_types.Config{
		SourcePath: "/source", KubeconfigPath: "/kube",
		ValuesPath: "/config/simple-hosts.yaml",
	}}
	resolved, err := task.resolveControlPlane(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Equal(t, resolved.sourcePath, "/source")
	assert.Equal(t, resolved.kubeconfigPath, "/kube")
	assert.Equal(t, resolved.imageRegistry, "")
	assert.Equal(t, resolved.imageTag, "")
}

func TestRunValuesFileModeDryRun(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	originalRecordFile := dante_exec.DefaultRecordFile
	dante_exec.DefaultExecMode = "dry-run"
	recordFile := filepath.Join(t.TempDir(), "dante-actions.jsonl")
	dante_exec.DefaultRecordFile = recordFile
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = originalMode
		dante_exec.DefaultRecordFile = originalRecordFile
	})

	config := task_types.Config{
		SourcePath:           "/source",
		KubeconfigPath:       "/kube",
		ValuesPath:           "/config/simple-hosts.yaml",
		ImageRegistry:        "registry.example/nico",
		ImageTag:             "custom-tag",
		RegistryPullSecret:   "top-secret",
		RegistryPullUsername: "pull-user",
	}
	assert.NilError(t, defaults.Set(&config))
	config.HelmQPS = 12
	config.HelmBurstLimit = 24
	task := Task{conf: config}

	results, err := task.Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, results.NicoAddMachineATronInstance != nil)
	result := results.NicoAddMachineATronInstance
	assert.Equal(t, result.Instances, 0)
	assert.Equal(t, result.SourcePath, "/source")
	assert.Equal(t, result.KubeconfigPath, "/kube")
	assert.Equal(t, result.ValuesPath, "/config/simple-hosts.yaml")
	assert.Equal(t, result.Mode, "override")
	assert.Equal(t, result.ImageRegistry, "registry.example/nico")
	assert.Equal(t, result.ImageTag, "custom-tag")
	assert.Equal(t, result.Release, "nico-machine-a-tron")
	assert.Equal(t, result.Namespace, "nico-mat")

	recorded, err := os.ReadFile(recordFile)
	assert.NilError(t, err)
	recordText := string(recorded)
	assert.Equal(t, strings.Count(recordText, `"action":"ssh run script"`), 1)
	assert.Assert(t, !strings.Contains(recordText, "top-secret"))
	expectedScript := "set -euo pipefail\n" +
		"export PATH=\"${HOME}/.local/bin:${HOME}/bin:/usr/local/bin:/snap/bin:${PATH}\"\n" +
		"export KUBECONFIG='/kube'\n" +
		"set -euo pipefail\n" +
		"[ -f '/source/helm-prereqs/setup-machine-a-tron.sh' ] || { echo 'machine-a-tron installer not found: /source/helm-prereqs/setup-machine-a-tron.sh' >&2; exit 1; }\n" +
		"[ -f '/config/simple-hosts.yaml' ] || { echo 'machine-a-tron values file not found: /config/simple-hosts.yaml' >&2; exit 1; }\n" +
		"grep -Fq -- 'VALUES_FILE=\"${VALUES_FILE:-' '/source/helm-prereqs/setup-machine-a-tron.sh' || { echo 'machine-a-tron installer does not support VALUES_FILE; update the NICo checkout' >&2; exit 1; }\n" +
		"grep -Fq -- 'if [[ \"${MAT_MULTIPOD:-0}\" != \"1\" ]]; then' '/source/helm-prereqs/setup-machine-a-tron.sh' || { echo 'machine-a-tron installer does not support MAT_MULTIPOD; update the NICo checkout' >&2; exit 1; }\n" +
		"cd '/source/helm-prereqs'\n" +
		"bash '/source/helm-prereqs/setup-machine-a-tron.sh' '-y'\n"
	expectedHashBytes := sha256.Sum256([]byte(expectedScript))
	expectedHash := hex.EncodeToString(expectedHashBytes[:])
	assert.Assert(t, strings.Contains(recordText, expectedHash), "dry-run action did not record the expected MAT script")
	assertDryRunInstallerEnvironment(t, recorded, []string{
		"DPU_PER_HOST", "HELM_BURST", "HELM_QPS", "HOST_COUNT", "MAT_IMAGE_REPO",
		"MAT_IMAGE_TAG", "MAT_MODE", "MAT_MULTIPOD", "MAT_NAMESPACE", "NICO_IMAGE_REGISTRY",
		"REGISTRY_PULL_SECRET", "REGISTRY_PULL_USERNAME", "VALUES_FILE",
	})
}

func TestRunValuesFileModeForwardsExplicitZeroDPULifecycleCount(t *testing.T) {
	originalMode := dante_exec.DefaultExecMode
	originalRecordFile := dante_exec.DefaultRecordFile
	dante_exec.DefaultExecMode = "dry-run"
	recordFile := filepath.Join(t.TempDir(), "dante-actions.jsonl")
	dante_exec.DefaultRecordFile = recordFile
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = originalMode
		dante_exec.DefaultRecordFile = originalRecordFile
	})

	config := task_types.Config{
		SourcePath:          "/source",
		KubeconfigPath:      "/kube",
		ValuesPath:          "/config/hosts-without-dpus.yaml",
		LifecycleHostCount:  intPointer(20),
		LifecycleDPUPerHost: intPointer(0),
	}
	results, err := (Task{conf: config}).Run(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Assert(t, results.NicoAddMachineATronInstance != nil)

	recorded, err := os.ReadFile(recordFile)
	assert.NilError(t, err)
	assertDryRunInstallerEnvironment(t, recorded, []string{
		"DPU_PER_HOST", "HELM_BURST", "HELM_QPS", "HOST_COUNT", "MAT_IMAGE_REPO",
		"MAT_IMAGE_TAG", "MAT_MODE", "MAT_MULTIPOD", "MAT_NAMESPACE", "NICO_IMAGE_REGISTRY",
		"REGISTRY_PULL_SECRET", "REGISTRY_PULL_USERNAME", "VALUES_FILE",
	})
}

func assertDryRunInstallerEnvironment(t *testing.T, recorded []byte, expected []string) {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSpace(string(recorded)), "\n") {
		event := struct {
			Action  string `json:"action"`
			Payload string `json:"payload"`
		}{}
		assert.NilError(t, json.Unmarshal([]byte(line), &event))
		if event.Action != "ssh run script" {
			continue
		}
		payload := map[string]any{}
		assert.NilError(t, json.Unmarshal([]byte(event.Payload), &payload))
		environment, ok := payload["env"].([]any)
		assert.Assert(t, ok, "dry-run payload does not contain installer environment names: %v", payload)
		actual := make([]string, 0, len(environment))
		for _, name := range environment {
			actual = append(actual, name.(string))
		}
		assert.DeepEqual(t, actual, expected)
		return
	}
	t.Fatal("dry-run did not record an SSH script action")
}

func TestRunRejectsRelativeRemoteValuesPathBeforeConnecting(t *testing.T) {
	task := Task{conf: task_types.Config{
		SourcePath: "/source", KubeconfigPath: "/kube", ValuesPath: "relative/mat.yaml",
	}}
	_, err := task.Run(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "absolute path on the NICo SSH host")
}

func TestRunRejectsInvalidInstallerSettingsBeforeConnecting(t *testing.T) {
	tests := []struct {
		name   string
		config task_types.Config
		error  string
	}{
		{
			name: "qps",
			config: task_types.Config{
				ValuesPath: "/config/mat.yaml", HelmQPS: -1, HelmBurstLimit: 30,
			},
			error: "helm_qps must not be negative",
		},
		{
			name: "burst limit",
			config: task_types.Config{
				ValuesPath: "/config/mat.yaml", HelmQPS: 15, HelmBurstLimit: -1,
			},
			error: "helm_burst_limit must not be negative",
		},
		{
			name:   "mode",
			config: task_types.Config{ValuesPath: "/config/mat.yaml", Mode: "direct"},
			error:  "mode must be",
		},
		{
			name: "unpaired lifecycle host count",
			config: task_types.Config{
				ValuesPath: "/config/mat.yaml", LifecycleHostCount: intPointer(20),
			},
			error: "must be set together",
		},
		{
			name: "unpaired lifecycle DPU count",
			config: task_types.Config{
				ValuesPath: "/config/mat.yaml", LifecycleDPUPerHost: intPointer(2),
			},
			error: "must be set together",
		},
		{
			name: "nonpositive lifecycle host count",
			config: task_types.Config{
				ValuesPath: "/config/mat.yaml", LifecycleHostCount: intPointer(0), LifecycleDPUPerHost: intPointer(0),
			},
			error: "lifecycle_host_count must be greater than zero",
		},
		{
			name: "negative lifecycle DPU count",
			config: task_types.Config{
				ValuesPath: "/config/mat.yaml", LifecycleHostCount: intPointer(20), LifecycleDPUPerHost: intPointer(-2),
			},
			error: "lifecycle_dpu_per_host must not be negative",
		},
		{
			name: "lifecycle count without values",
			config: task_types.Config{
				Instances: 10, LifecycleHostCount: intPointer(20), LifecycleDPUPerHost: intPointer(2),
			},
			error: "lifecycle counts require values_path",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			task := Task{conf: test.config}
			_, err := task.Run(tasks.WorkflowResults{})
			assert.ErrorContains(t, err, test.error)
		})
	}
}

func intPointer(value int) *int { return &value }

func TestResolveControlPlaneAllowsImageRepositoryOverride(t *testing.T) {
	task := Task{conf: task_types.Config{
		SourcePath: "/config/source", KubeconfigPath: "/config/kubeconfig",
		ImageRegistry: "config.example/nico", ImageTag: "config-tag",
	}}
	resolved, err := task.resolveControlPlane(tasks.WorkflowResults{
		ConfigureNico:      &configure_nico.Result{SourcePath: "/results/source"},
		DeployNicoMicrok8s: &deploy_nico_microk8s.Result{KubeconfigPath: "/results/kubeconfig"},
		BuildNicoImages:    &build_nico_images.Result{Registry: "results.example/nico", Tag: "results-tag"},
	})
	assert.NilError(t, err)
	assert.Equal(t, resolved.sourcePath, "/results/source")
	assert.Equal(t, resolved.kubeconfigPath, "/results/kubeconfig")
	assert.Equal(t, resolved.imageRegistry, "config.example/nico")
	assert.Equal(t, resolved.imageTag, "config-tag")
}

func TestResolveControlPlaneUsesBuildNicoImagesResult(t *testing.T) {
	task := Task{conf: task_types.Config{KubeconfigPath: "/kube"}}
	resolved, err := task.resolveControlPlane(tasks.WorkflowResults{
		BuildNicoImages: &build_nico_images.Result{
			SourcePath: "/results/source", Registry: "results.example/nico", Tag: "results-tag",
			Images: []string{"nico", "machine-a-tron"},
		},
	})
	assert.NilError(t, err)
	assert.Equal(t, resolved.sourcePath, "/results/source")
	assert.Equal(t, resolved.imageRegistry, "results.example/nico")
	assert.Equal(t, resolved.imageTag, "results-tag")
}

func TestResolveControlPlaneUsesBuildImageResultWhenNoOverride(t *testing.T) {
	task := Task{conf: task_types.Config{SourcePath: "/source", KubeconfigPath: "/kube"}}
	resolved, err := task.resolveControlPlane(tasks.WorkflowResults{
		BuildNicoImages: &build_nico_images.Result{
			Registry: "results.example/nico", Tag: "results-tag", Images: []string{"machine-a-tron"},
		},
	})
	assert.NilError(t, err)
	assert.Equal(t, resolved.imageRegistry, "results.example/nico")
	assert.Equal(t, resolved.imageTag, "results-tag")
}

func TestResolveControlPlaneRejectsBuildWithoutMachineATron(t *testing.T) {
	task := Task{conf: task_types.Config{SourcePath: "/source", KubeconfigPath: "/kube"}}
	_, err := task.resolveControlPlane(tasks.WorkflowResults{
		BuildNicoImages: &build_nico_images.Result{
			Registry: "results.example/nico", Tag: "results-tag", Images: []string{"nico"},
		},
	})
	assert.ErrorContains(t, err, "without disabling machine-a-tron")
}

func TestResolveControlPlaneUsesConfigurationFallbacks(t *testing.T) {
	task := Task{
		conf: task_types.Config{
			SourcePath: "/config/source", ImageRegistry: "config.example/nico", ImageTag: "config-tag",
		},
		workflowConf: tasks.WorkflowConfig{K8s: kubectl.Config{KubeConfigPath: "/global/kubeconfig"}},
	}
	resolved, err := task.resolveControlPlane(tasks.WorkflowResults{})
	assert.NilError(t, err)
	assert.Equal(t, resolved.sourcePath, "/config/source")
	assert.Equal(t, resolved.kubeconfigPath, "/global/kubeconfig")
	assert.Equal(t, resolved.imageRegistry, "config.example/nico")
	assert.Equal(t, resolved.imageTag, "config-tag")
}

func TestResolveControlPlaneUsesRemoteK3sKubeconfigResult(t *testing.T) {
	task := Task{conf: task_types.Config{
		SourcePath: "/source", ImageRegistry: "registry.example/nico", ImageTag: "tag",
	}}
	resolved, err := task.resolveControlPlane(tasks.WorkflowResults{
		DeployNicoK3s: &deploy_nico_k3s.Result{KubeconfigPath: "/remote/k3s.yaml"},
	})
	assert.NilError(t, err)
	assert.Equal(t, resolved.kubeconfigPath, "/remote/k3s.yaml")
}

func TestResolveControlPlaneDoesNotUseOperatorKubeconfigResult(t *testing.T) {
	task := Task{conf: task_types.Config{
		SourcePath: "/source", KubeconfigPath: "/remote/config.yaml",
		ImageRegistry: "registry.example/nico", ImageTag: "tag",
	}}
	resolved, err := task.resolveControlPlane(tasks.WorkflowResults{
		GetKubeConfig: &get_kube_config.Result{KubeConfig: "/operator/config.yaml"},
	})
	assert.NilError(t, err)
	assert.Equal(t, resolved.kubeconfigPath, "/remote/config.yaml")
}

func TestResolveControlPlaneReportsActionableMissingInputs(t *testing.T) {
	task := Task{}
	_, err := task.resolveControlPlane(tasks.WorkflowResults{})
	assert.ErrorContains(t, err, "run configure-nico")
	assert.ErrorContains(t, err, "run deploy-nico-microk8s/deploy-nico-k3s")
	assert.ErrorContains(t, err, "run build-nico-images first without disabling machine-a-tron")
	assert.ErrorContains(t, err, "NICO_IMAGE_REGISTRY")
	assert.ErrorContains(t, err, "MAT_IMAGE_TAG")
}

func TestSourceFromNicoValuesPath(t *testing.T) {
	assert.Equal(t, sourceFromNicoValuesPath("/home/nico/infra-controller/helm-prereqs/values/nico-core.yaml"), "/home/nico/infra-controller")
	assert.Equal(t, sourceFromNicoValuesPath("/custom/nico-core.yaml"), "")
}
