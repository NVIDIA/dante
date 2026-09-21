// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_stratum_sim

import (
	"errors"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/tasks"

	types "github.com/nvidia/dante/src/dante/tasks/dsx/stratumsim/destroy_nico_stratum_sim/types"
)

const (
	TaskName    = "destroy-nico-stratum-sim"
	Description = "Stops DANTE-owned StratumSIM forwards and removes the owned MicroK8s namespace"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyNicoStratumSim, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	if t.conf.Confirm == nil || !*t.conf.Confirm {
		return r, fmt.Errorf("%s requires confirm: true", TaskName)
	}
	proxyConf := report_visualizer.NormalizeStratumSIMProxyConfig(t.workflowConf.Global.Visualizer.StratumSIMProxy)
	localErr := stratumsim.StopRetainedStratumSIMTunnel(proxyConf.LocalHost, proxyConf.LocalPort)
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, errors.Join(localErr, err)
	}
	defer closeSSH()
	client := stratumsim.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	forwardErr := client.StopStratumSIMEndpointForward(stratumsim.StratumSIMEndpointForwardRequest{
		Namespace: t.conf.Namespace, Service: t.conf.Service,
		LocalPort: t.conf.RemoteForwardPort, ServicePort: t.conf.ServicePort,
	})
	destroyed, destroyErr := client.DestroyStratumSIM(stratumsim.DestroyStratumSIMRequest{
		Confirm: true, Namespace: t.conf.Namespace, WaitTimeoutSeconds: t.conf.WaitTimeoutSeconds,
	})
	if localErr != nil || forwardErr != nil || destroyErr != nil {
		return r, errors.Join(
			wrapError("stop StratumSIM local SSH forward", localErr),
			wrapError("stop StratumSIM target-host port-forward", forwardErr),
			wrapError("destroy StratumSIM", destroyErr),
		)
	}
	r.DestroyNicoStratumSim = &types.Result{Namespace: destroyed.Namespace, Removed: destroyed.Removed}
	return r, nil
}

func wrapError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}
