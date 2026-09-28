// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_add_machine_a_tron_instance

import (
	"testing"

	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	dntypes "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"

	"github.com/creasty/defaults"
	kubectl "github.com/nvidia/dante/src/dante/pkg/kubectl/types"
	"github.com/nvidia/dante/src/dante/tasks"
	build_nico_images "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_images/types"
	deploy_nico_k3s "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/cluster/deploy_nico_k3s/types"
	deploy_nico_microk8s "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/cluster/deploy_nico_microk8s/types"
	configure_nico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/config/configure_nico/types"
	task_types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/nico_add_machine_a_tron_instance/types"
	get_kube_config "github.com/nvidia/dante/src/dante/tasks/get_kube_config/types"
	"gotest.tools/v3/assert"
)

func TestConfigDefaultsToTenInstances(t *testing.T) {
	config := task_types.Config{}
	assert.NilError(t, defaults.Set(&config))
	assert.Equal(t, config.Instances, 10)
}

func TestResolveControlPlaneAllowsImageRepositoryOverride(t *testing.T) {
	task := stage{conf: task_types.Config{
		SourcePath: "/config/source", KubeconfigPath: "/config/kubeconfig",
		ImageRegistry: "config.example/nico", ImageTag: "config-tag",
	}}
	resolved, err := task.resolveControlPlane(&stages.Results{Result: dntypes.Result{
		ConfigureNico:      &configure_nico.Result{SourcePath: "/results/source"},
		DeployNicoMicrok8s: &deploy_nico_microk8s.Result{KubeconfigPath: "/results/kubeconfig"},
		BuildNicoImages:    &build_nico_images.Result{Registry: "results.example/nico", Tag: "results-tag"},
	}})
	assert.NilError(t, err)
	assert.Equal(t, resolved.sourcePath, "/results/source")
	assert.Equal(t, resolved.kubeconfigPath, "/results/kubeconfig")
	assert.Equal(t, resolved.imageRegistry, "config.example/nico")
	assert.Equal(t, resolved.imageTag, "config-tag")
}

func TestResolveControlPlaneUsesBuildNicoImagesResult(t *testing.T) {
	task := stage{conf: task_types.Config{KubeconfigPath: "/kube"}}
	resolved, err := task.resolveControlPlane(&stages.Results{Result: dntypes.Result{
		BuildNicoImages: &build_nico_images.Result{
			SourcePath: "/results/source", Registry: "results.example/nico", Tag: "results-tag",
			Images: []string{"nico", "machine-a-tron"},
		},
	}})
	assert.NilError(t, err)
	assert.Equal(t, resolved.sourcePath, "/results/source")
	assert.Equal(t, resolved.imageRegistry, "results.example/nico")
	assert.Equal(t, resolved.imageTag, "results-tag")
}

func TestResolveControlPlaneUsesBuildImageResultWhenNoOverride(t *testing.T) {
	task := stage{conf: task_types.Config{SourcePath: "/source", KubeconfigPath: "/kube"}}
	resolved, err := task.resolveControlPlane(&stages.Results{Result: dntypes.Result{
		BuildNicoImages: &build_nico_images.Result{
			Registry: "results.example/nico", Tag: "results-tag", Images: []string{"machine-a-tron"},
		},
	}})
	assert.NilError(t, err)
	assert.Equal(t, resolved.imageRegistry, "results.example/nico")
	assert.Equal(t, resolved.imageTag, "results-tag")
}

func TestResolveControlPlaneRejectsBuildWithoutMachineATron(t *testing.T) {
	task := stage{conf: task_types.Config{SourcePath: "/source", KubeconfigPath: "/kube"}}
	_, err := task.resolveControlPlane(&stages.Results{Result: dntypes.Result{
		BuildNicoImages: &build_nico_images.Result{
			Registry: "results.example/nico", Tag: "results-tag", Images: []string{"nico"},
		},
	}})
	assert.ErrorContains(t, err, "without disabling machine-a-tron")
}

func TestResolveControlPlaneUsesConfigurationFallbacks(t *testing.T) {
	task := stage{
		conf: task_types.Config{
			SourcePath: "/config/source", ImageRegistry: "config.example/nico", ImageTag: "config-tag",
		},
		workflowConf: tasks.WorkflowConfig{K8s: kubectl.Config{KubeConfigPath: "/global/kubeconfig"}},
	}
	resolved, err := task.resolveControlPlane(&stages.Results{})
	assert.NilError(t, err)
	assert.Equal(t, resolved.sourcePath, "/config/source")
	assert.Equal(t, resolved.kubeconfigPath, "/global/kubeconfig")
	assert.Equal(t, resolved.imageRegistry, "config.example/nico")
	assert.Equal(t, resolved.imageTag, "config-tag")
}

func TestResolveControlPlaneUsesRemoteK3sKubeconfigResult(t *testing.T) {
	task := stage{conf: task_types.Config{
		SourcePath: "/source", ImageRegistry: "registry.example/nico", ImageTag: "tag",
	}}
	resolved, err := task.resolveControlPlane(&stages.Results{Result: dntypes.Result{
		DeployNicoK3s: &deploy_nico_k3s.Result{KubeconfigPath: "/remote/k3s.yaml"},
	}})
	assert.NilError(t, err)
	assert.Equal(t, resolved.kubeconfigPath, "/remote/k3s.yaml")
}

func TestResolveControlPlaneDoesNotUseOperatorKubeconfigResult(t *testing.T) {
	task := stage{conf: task_types.Config{
		SourcePath: "/source", KubeconfigPath: "/remote/config.yaml",
		ImageRegistry: "registry.example/nico", ImageTag: "tag",
	}}
	resolved, err := task.resolveControlPlane(&stages.Results{Workflow: tasks.WorkflowResults{
		GetKubeConfig: &get_kube_config.Result{KubeConfig: "/operator/config.yaml"},
	}})
	assert.NilError(t, err)
	assert.Equal(t, resolved.kubeconfigPath, "/remote/config.yaml")
}

func TestResolveControlPlaneReportsActionableMissingInputs(t *testing.T) {
	task := stage{}
	_, err := task.resolveControlPlane(&stages.Results{})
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
