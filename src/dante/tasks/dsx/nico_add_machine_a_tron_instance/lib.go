// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_add_machine_a_tron_instance

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/nico_add_machine_a_tron_instance/types"
)

const (
	TaskName    = "nico-add-machine-a-tron-instance"
	Description = "Adds a configurable fleet of machine-a-tron simulated hosts to a deployed NICo control plane"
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
	if t.conf.Instances <= 0 {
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
	result, err := nico.NewRemoteClient(sshClient, control.kubeconfigPath).AddMachineATronInstances(nico.MachineATronRequest{
		SourcePath: control.sourcePath, Instances: t.conf.Instances,
		ImageRegistry: control.imageRegistry, ImageTag: control.imageTag,
		Namespace: t.conf.Namespace, RegistryPullUsername: t.conf.RegistryPullUsername,
		RegistryPullSecret: t.conf.RegistryPullSecret,
	})
	if err != nil {
		return r, err
	}
	r.NicoAddMachineATronInstance = &types.Result{
		Instances: result.Instances, SourcePath: result.SourcePath,
		KubeconfigPath: control.kubeconfigPath, ImageRegistry: result.ImageRegistry,
		ImageTag: result.ImageTag, Release: result.Release, Namespace: result.Namespace,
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
	// Explicit task values allow machine-a-tron to come from a different
	// repository (for example NGC). The shared build result is only eligible
	// when it records that machine-a-tron was included.
	builtMachineATron := r.BuildNicoImages != nil && includesImage(r.BuildNicoImages.Images, "machine-a-tron")
	if strings.TrimSpace(t.conf.ImageRegistry) != "" {
		resolved.imageRegistry = t.conf.ImageRegistry
	} else if builtMachineATron {
		resolved.imageRegistry = r.BuildNicoImages.Registry
	}
	if strings.TrimSpace(t.conf.ImageTag) != "" {
		resolved.imageTag = t.conf.ImageTag
	} else if builtMachineATron {
		resolved.imageTag = r.BuildNicoImages.Tag
	}

	missing := make([]string, 0, 4)
	if strings.TrimSpace(resolved.sourcePath) == "" {
		missing = append(missing, "source path: run configure-nico (or deploy-nico-prerequisites) first, or set tasks.nico-add-machine-a-tron-instance.source_path")
	}
	if strings.TrimSpace(resolved.kubeconfigPath) == "" {
		missing = append(missing, "remote kubeconfig: run deploy-nico-microk8s/deploy-nico-k3s first, or set tasks.nico-add-machine-a-tron-instance.kubeconfig_path (or k8s.kubeconfig_path)")
	}
	if strings.TrimSpace(resolved.imageRegistry) == "" {
		missing = append(missing, "image registry: run build-nico-images first without disabling machine-a-tron, or set tasks.nico-add-machine-a-tron-instance.image_registry / NICO_IMAGE_REGISTRY")
	}
	if strings.TrimSpace(resolved.imageTag) == "" {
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
