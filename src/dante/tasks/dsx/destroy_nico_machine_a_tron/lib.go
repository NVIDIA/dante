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
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_machine_a_tron/types"
)

const (
	TaskName    = "destroy-nico-machine-a-tron"
	Description = "Runs the upstream simulation-only Machine-a-Tron cleanup contract"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyNicoMachineATron, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	if !enabled(t.conf.Confirm) {
		return r, fmt.Errorf("%s requires confirm: true; cleanup truncates all NICo machine inventory and is only safe for simulation-only clusters", TaskName)
	}
	sourcePath := strings.TrimSpace(t.conf.SourcePath)
	if sourcePath == "" && r.ConfigureNico != nil {
		sourcePath = strings.TrimSpace(r.ConfigureNico.SourcePath)
	}
	if sourcePath == "" {
		return r, fmt.Errorf("%s requires source_path or a configure-nico result with source_path", TaskName)
	}
	namespace := strings.TrimSpace(t.conf.Namespace)
	if namespace == "" {
		namespace = "nico-mat"
	}

	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	result, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).DestroyMachineATron(t.destroyRequest(sourcePath, namespace))
	if err != nil {
		return r, err
	}
	r.DestroyNicoMachineATron = &types.Result{
		SourcePath: sourcePath, Release: result.Release, Namespace: result.Namespace,
		Removed: result.Removed, NamespaceRemoved: result.NamespaceRemoved,
	}
	return r, nil
}

func (t Task) destroyRequest(sourcePath, namespace string) nico.DestroyMachineATronRequest {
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
