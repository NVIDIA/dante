// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_add_machine_a_tron_instance

import (
	"fmt"
	"path"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/nico_add_machine_a_tron_instance/types"
)

const (
	TaskName    = "nico-add-machine-a-tron-instance"
	Description = "Deploys lifecycle-managed machine-a-tron simulated infrastructure to a NICo control plane"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

type controlPlane struct {
	sourcePath, kubeconfigPath, imageRegistry, imageTag string
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.NicoAddMachineATronInstance, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	valuesPath := strings.TrimSpace(t.conf.ValuesPath)
	if valuesPath != "" && !path.IsAbs(valuesPath) {
		return r, fmt.Errorf("nico-add-machine-a-tron-instance values_path must be an absolute path on the NICo SSH host")
	}
	mode := strings.ToLower(strings.TrimSpace(t.conf.Mode))
	if mode == "" {
		mode = "override"
	}
	if mode != "override" && mode != "scale" {
		return r, fmt.Errorf("nico-add-machine-a-tron-instance mode must be %q or %q", "override", "scale")
	}
	if t.conf.HelmQPS < 0 {
		return r, fmt.Errorf("nico-add-machine-a-tron-instance helm_qps must not be negative")
	}
	if t.conf.HelmBurstLimit < 0 {
		return r, fmt.Errorf("nico-add-machine-a-tron-instance helm_burst_limit must not be negative")
	}
	lifecycleHostCountSet := t.conf.LifecycleHostCount != nil && *t.conf.LifecycleHostCount != -1
	lifecycleDPUPerHostSet := t.conf.LifecycleDPUPerHost != nil && *t.conf.LifecycleDPUPerHost != -1
	if lifecycleHostCountSet != lifecycleDPUPerHostSet {
		return r, fmt.Errorf("nico-add-machine-a-tron-instance lifecycle_host_count and lifecycle_dpu_per_host must be set together")
	}
	if lifecycleHostCountSet {
		if valuesPath == "" {
			return r, fmt.Errorf("nico-add-machine-a-tron-instance lifecycle counts require values_path")
		}
		if *t.conf.LifecycleHostCount <= 0 {
			return r, fmt.Errorf("nico-add-machine-a-tron-instance lifecycle_host_count must be greater than zero")
		}
		if *t.conf.LifecycleDPUPerHost < 0 {
			return r, fmt.Errorf("nico-add-machine-a-tron-instance lifecycle_dpu_per_host must not be negative")
		}
	}
	if valuesPath == "" && mode == "override" && t.conf.Instances <= 0 {
		return r, fmt.Errorf("nico-add-machine-a-tron-instance instances must be greater than zero; set tasks.%s.instances", TaskName)
	}
	control, err := t.resolveControlPlane(r)
	if err != nil {
		return r, err
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	var lifecycleHostCount, lifecycleDPUPerHost *int
	if lifecycleHostCountSet {
		lifecycleHostCount = t.conf.LifecycleHostCount
		lifecycleDPUPerHost = t.conf.LifecycleDPUPerHost
	}
	result, err := nico.NewRemoteClient(sshClient, control.kubeconfigPath).AddMachineATronInstances(nico.MachineATronRequest{
		SourcePath:           control.sourcePath,
		Instances:            t.conf.Instances,
		ValuesPath:           valuesPath,
		LifecycleHostCount:   lifecycleHostCount,
		LifecycleDPUPerHost:  lifecycleDPUPerHost,
		Mode:                 mode,
		ImageRegistry:        control.imageRegistry,
		ImageTag:             control.imageTag,
		Namespace:            t.conf.Namespace,
		RegistryPullUsername: t.conf.RegistryPullUsername,
		RegistryPullSecret:   t.conf.RegistryPullSecret,
		HelmQPS:              t.conf.HelmQPS,
		HelmBurstLimit:       t.conf.HelmBurstLimit,
	})
	if err != nil {
		return r, err
	}
	r.NicoAddMachineATronInstance = &types.Result{
		Instances:      result.Instances,
		SourcePath:     result.SourcePath,
		KubeconfigPath: control.kubeconfigPath,
		ValuesPath:     result.ValuesPath,
		Mode:           result.Mode,
		ImageRegistry:  result.ImageRegistry,
		ImageTag:       result.ImageTag,
		Release:        result.Release,
		Namespace:      result.Namespace,
	}
	return r, nil
}

func (t Task) resolveControlPlane(r tasks.WorkflowResults) (controlPlane, error) {
	resolved := controlPlane{}
	for _, candidate := range []string{
		valueOrEmpty(r.ConfigureNico, func() string { return r.ConfigureNico.SourcePath }),
		valueOrEmpty(r.DeployNicoPrerequisites, func() string { return r.DeployNicoPrerequisites.SourcePath }),
		valueOrEmpty(r.DeployNicoCore, func() string { return sourceFromNicoValuesPath(r.DeployNicoCore.ValuesPath) }),
		valueOrEmpty(r.DeployNicoRest, func() string { return sourceFromNicoValuesPath(r.DeployNicoRest.ValuesPath) }),
		valueOrEmpty(r.DeployNicoSiteAgent, func() string { return sourceFromNicoValuesPath(r.DeployNicoSiteAgent.ValuesPath) }),
		valueOrEmpty(r.PrepareNicoLabConfig, func() string { return r.PrepareNicoLabConfig.SourcePath }),
		valueOrEmpty(r.CheckoutNicoSource, func() string { return r.CheckoutNicoSource.SourcePath }),
		valueOrEmpty(r.BuildNicoImages, func() string { return r.BuildNicoImages.SourcePath }),
		t.conf.SourcePath,
	} {
		if strings.TrimSpace(candidate) != "" {
			resolved.sourcePath = candidate
			break
		}
	}
	for _, candidate := range []string{
		valueOrEmpty(r.DeployNicoMicrok8s, func() string { return r.DeployNicoMicrok8s.KubeconfigPath }),
		valueOrEmpty(r.DeployNicoK3s, func() string { return r.DeployNicoK3s.KubeconfigPath }),
		t.conf.KubeconfigPath,
		t.workflowConf.K8s.KubeConfigPath,
	} {
		if strings.TrimSpace(candidate) != "" {
			resolved.kubeconfigPath = candidate
			break
		}
	}
	valuesMode := strings.TrimSpace(t.conf.ValuesPath) != ""
	// Explicit task values can select a different image even with a custom
	// values file. Build output is used only for the built-in installer values.
	builtMachineATron := r.BuildNicoImages != nil && includesImage(r.BuildNicoImages.Images, "machine-a-tron")
	if strings.TrimSpace(t.conf.ImageRegistry) != "" {
		resolved.imageRegistry = t.conf.ImageRegistry
	} else if !valuesMode && builtMachineATron {
		resolved.imageRegistry = r.BuildNicoImages.Registry
	}
	if strings.TrimSpace(t.conf.ImageTag) != "" {
		resolved.imageTag = t.conf.ImageTag
	} else if !valuesMode && builtMachineATron {
		resolved.imageTag = r.BuildNicoImages.Tag
	}

	missing := make([]string, 0, 4)
	if strings.TrimSpace(resolved.sourcePath) == "" {
		missing = append(missing, "source path: run configure-nico (or deploy-nico-prerequisites) first, or set tasks.nico-add-machine-a-tron-instance.source_path")
	}
	if strings.TrimSpace(resolved.kubeconfigPath) == "" {
		missing = append(missing, "remote kubeconfig: run deploy-nico-microk8s/deploy-nico-k3s first, or set tasks.nico-add-machine-a-tron-instance.kubeconfig_path (or k8s.kubeconfig_path)")
	}
	if !valuesMode && strings.TrimSpace(resolved.imageRegistry) == "" {
		missing = append(missing, "image registry: run build-nico-images first without disabling machine-a-tron, or set tasks.nico-add-machine-a-tron-instance.image_registry / NICO_IMAGE_REGISTRY")
	}
	if !valuesMode && strings.TrimSpace(resolved.imageTag) == "" {
		missing = append(missing, "image tag: run build-nico-images first without disabling machine-a-tron, or set tasks.nico-add-machine-a-tron-instance.image_tag / MAT_IMAGE_TAG")
	}
	if len(missing) > 0 {
		return controlPlane{}, fmt.Errorf("nico-add-machine-a-tron-instance cannot resolve NICo control-plane inputs:\n- %s", strings.Join(missing, "\n- "))
	}
	return resolved, nil
}

func sourceFromNicoValuesPath(value string) string {
	const marker = "/helm-prereqs/"
	normalized := strings.ReplaceAll(strings.TrimSpace(value), "\\", "/")
	index := strings.LastIndex(normalized, marker)
	if index <= 0 {
		return ""
	}
	return normalized[:index]
}

func valueOrEmpty[T any](pointer *T, value func() string) string {
	if pointer == nil {
		return ""
	}
	return value()
}

func includesImage(images []string, expected string) bool {
	for _, image := range images {
		if image == expected {
			return true
		}
	}
	return false
}
