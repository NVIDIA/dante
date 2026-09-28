// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_machine_a_tron

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/simulator/destroy_nico_machine_a_tron/types"
)

const (
	stageName = "destroy-nico-machine-a-tron"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the destroy-nico-machine-a-tron stage: Runs the upstream
// simulation-only Machine-a-Tron cleanup contract. It records its result on
// prior.DestroyNicoMachineATron so later stages can consume it, and also
// returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DestroyNicoMachineATron, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	if !enabled(t.conf.Confirm) {
		return fmt.Errorf("%s requires confirm: true; cleanup truncates all NICo machine inventory and is only safe for simulation-only clusters", stageName)
	}
	sourcePath := strings.TrimSpace(t.conf.SourcePath)
	if sourcePath == "" && prior.Deploy.ConfigureNico != nil {
		sourcePath = strings.TrimSpace(prior.Deploy.ConfigureNico.SourcePath)
	}
	if sourcePath == "" {
		return fmt.Errorf("%s requires source_path or a configure-nico result with source_path", stageName)
	}
	namespace := strings.TrimSpace(t.conf.Namespace)
	if namespace == "" {
		namespace = "nico-mat"
	}

	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	result, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow)).DestroyMachineATron(t.destroyRequest(sourcePath, namespace))
	if err != nil {
		return err
	}
	prior.DestroyNicoMachineATron = &types.Result{
		SourcePath: sourcePath, Release: result.Release, Namespace: result.Namespace,
		Removed: result.Removed, NamespaceRemoved: result.NamespaceRemoved,
	}
	return nil
}

func (t stage) destroyRequest(sourcePath, namespace string) nico.DestroyMachineATronRequest {
	return nico.DestroyMachineATronRequest{
		SourcePath:                 sourcePath,
		Namespace:                  namespace,
		ForceCleanupWithoutRelease: enabled(t.conf.ForceCleanupWithoutRelease),
		DeleteNamespace:            enabled(t.conf.DeleteNamespace),
		WaitTimeoutSeconds:         t.conf.WaitTimeoutSeconds,
		KeepDatabase:               enabled(t.conf.KeepDatabase),
		KeepNicoCoreConfig:         enabled(t.conf.KeepNicoCoreConfig),
		KeepVaultCredential:        enabled(t.conf.KeepVaultCredential),
		KeepDPFCustomResources:     enabled(t.conf.KeepDPFCustomResources),
		Confirm:                    enabled(t.conf.Confirm),
	}
}

func enabled(value *bool) bool {
	return value != nil && *value
}
