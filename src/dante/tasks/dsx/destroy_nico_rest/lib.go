// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_rest

import (
	"errors"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nico_rest/types"
)

const (
	TaskName    = "destroy-nico-rest"
	Description = "Uninstalls the NICo REST and Temporal releases and removes their namespaces"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyNicoRest, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	sourcePath := t.conf.SourcePath
	if sourcePath == "" && r.ConfigureNico != nil {
		sourcePath = r.ConfigureNico.SourcePath
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	forwardErr := client.StopRESTEndpointForwards()
	kubernetesProxy := report_visualizer.NormalizeNICoKubernetesProxyConfig(t.workflowConf.Global.Visualizer.NICoK8sProxy)
	kubernetesStatusProxy := client.KubernetesStatusProxy(nico.KubernetesStatusProxyRequest{Port: kubernetesProxy.LocalPort})
	kubernetesProxyErr := kubernetesStatusProxy.StopProxy()
	result, destroyErr := client.DestroyREST(nico.DestroyRESTRequest{
		Confirm: t.conf.Confirm != nil && *t.conf.Confirm, SourcePath: sourcePath,
		WaitTimeoutSeconds: t.conf.WaitTimeoutSeconds,
	})
	if forwardErr != nil || kubernetesProxyErr != nil || destroyErr != nil {
		return r, errors.Join(
			wrapDestroyError("stop NICo REST endpoint forwards", forwardErr),
			wrapDestroyError("stop NICo Kubernetes status proxy", kubernetesProxyErr),
			wrapDestroyError("destroy NICo REST platform", destroyErr),
		)
	}
	r.DestroyNicoRest = &types.Result{Removed: result.Removed, NamespaceRemoved: result.NamespaceRemoved}
	return r, nil
}

func wrapDestroyError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}
