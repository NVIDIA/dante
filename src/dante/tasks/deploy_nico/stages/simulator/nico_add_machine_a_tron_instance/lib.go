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
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/simulator/nico_add_machine_a_tron_instance/types"
)

const (
	stageName = "nico-add-machine-a-tron-instance"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

type controlPlane struct {
	sourcePath, kubeconfigPath, imageRegistry, imageTag string
}

// Run executes the nico-add-machine-a-tron-instance stage: Adds a configurable
// fleet of machine-a-tron simulated hosts to a deployed NICo control plane. It
// records its result on prior.NicoAddMachineATronInstance so later stages can
// consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.NicoAddMachineATronInstance, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	if t.conf.Instances <= 0 {
		return fmt.Errorf("nico-add-machine-a-tron-instance instances must be greater than zero; set tasks.%s.instances", stageName)
	}
	control, err := t.resolveControlPlane(prior)
	if err != nil {
		return err
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	result, err := nico.NewRemoteClient(sshClient, control.kubeconfigPath).AddMachineATronInstances(nico.MachineATronRequest{
		SourcePath: control.sourcePath, Instances: t.conf.Instances,
		ImageRegistry: control.imageRegistry, ImageTag: control.imageTag,
		Namespace: t.conf.Namespace, RegistryPullUsername: t.conf.RegistryPullUsername,
		RegistryPullSecret: t.conf.RegistryPullSecret,
	})
	if err != nil {
		return err
	}
	prior.NicoAddMachineATronInstance = &types.Result{
		Instances: result.Instances, SourcePath: result.SourcePath,
		KubeconfigPath: control.kubeconfigPath, ImageRegistry: result.ImageRegistry,
		ImageTag: result.ImageTag, Release: result.Release, Namespace: result.Namespace,
	}
	return nil
}

func (t stage) resolveControlPlane(prior *stages.Results) (controlPlane, error) {
	resolved := controlPlane{}
	for _, candidate := range []string{
		valueOrEmpty(prior.ConfigureNico, func() string { return prior.ConfigureNico.SourcePath }),
		valueOrEmpty(prior.DeployNicoPrerequisites, func() string { return prior.DeployNicoPrerequisites.SourcePath }),
		valueOrEmpty(prior.DeployNicoCore, func() string { return sourceFromNicoValuesPath(prior.DeployNicoCore.ValuesPath) }),
		valueOrEmpty(prior.DeployNicoRest, func() string { return sourceFromNicoValuesPath(prior.DeployNicoRest.ValuesPath) }),
		valueOrEmpty(prior.DeployNicoSiteAgent, func() string { return sourceFromNicoValuesPath(prior.DeployNicoSiteAgent.ValuesPath) }),
		valueOrEmpty(prior.PrepareNicoLabConfig, func() string { return prior.PrepareNicoLabConfig.SourcePath }),
		valueOrEmpty(prior.CheckoutNicoSource, func() string { return prior.CheckoutNicoSource.SourcePath }),
		valueOrEmpty(prior.BuildNicoImages, func() string { return prior.BuildNicoImages.SourcePath }),
		t.conf.SourcePath,
	} {
		if strings.TrimSpace(candidate) != "" {
			resolved.sourcePath = candidate
			break
		}
	}
	for _, candidate := range []string{
		valueOrEmpty(prior.DeployNicoMicrok8s, func() string { return prior.DeployNicoMicrok8s.KubeconfigPath }),
		valueOrEmpty(prior.DeployNicoK3s, func() string { return prior.DeployNicoK3s.KubeconfigPath }),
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
	builtMachineATron := prior.BuildNicoImages != nil && includesImage(prior.BuildNicoImages.Images, "machine-a-tron")
	if strings.TrimSpace(t.conf.ImageRegistry) != "" {
		resolved.imageRegistry = t.conf.ImageRegistry
	} else if builtMachineATron {
		resolved.imageRegistry = prior.BuildNicoImages.Registry
	}
	if strings.TrimSpace(t.conf.ImageTag) != "" {
		resolved.imageTag = t.conf.ImageTag
	} else if builtMachineATron {
		resolved.imageTag = prior.BuildNicoImages.Tag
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
