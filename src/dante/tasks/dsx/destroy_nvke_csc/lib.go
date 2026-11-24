// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvke_csc

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nvke"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_nvke_csc/types"
)

const (
	TaskName    = "destroy-nvke-csc"
	Description = "Removes the NVKE common-services cluster that provision-nvke-csc created: resets the node and removes its bootstrap state, routes and outputs"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// InitTask rejects unusable settings before the workflow starts.
func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{conf: c.Tasks.DestroyNvkeCsc, workflowConf: c}
	if t.conf.Skip == nil || !*t.conf.Skip {
		if err := nvke.ValidateDestroy(t.request()); err != nil {
			return nil, fmt.Errorf("%s: %w", TaskName, err)
		}
	}
	return t, nil
}

func (Task) GetName() string { return TaskName }

func (t Task) request() nvke.DestroyRequest {
	c := t.conf
	return nvke.DestroyRequest{
		HostContainer: c.HostContainer, Operator: c.Operator, Guest: c.Guest, GuestDir: c.GuestDir, Dir: c.Dir,
		ClusterName: c.ClusterName, ConfirmCluster: c.ConfirmCluster, ResetNode: c.ResetNode == nil || *c.ResetNode,
	}
}

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return results, nil
	}
	req := t.request()
	if err := nvke.ValidateDestroy(req); err != nil {
		return results, err
	}
	client := nvke.NewClient(func() (dante_ssh.Client, func(), error) {
		connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
			Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("connect to the site host: %w", err)
		}
		if err := dante_ssh.RequireClient(connection.Client); err != nil {
			dante_ssh.CloseClient(connection.Client)
			return nil, nil, err
		}
		return connection.Client, func() { dante_ssh.CloseClient(connection.Client) }, nil
	})
	result, err := client.Destroy(context.Background(), req)
	results.DestroyNvkeCsc = &result
	if err == nil {
		log.Info(TaskName+" finished", "cluster", result.ClusterName, "state", result.State, "guest_reachable", result.GuestReachable,
			"node_reset", result.NodeReset, "validation", result.Validation)
	}
	return results, err
}
