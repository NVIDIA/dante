// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_rms_tests

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_test"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_rms_tests/types"
)

const (
	TaskName    = "destroy-rms-tests"
	Description = "Removes the RMS test stack or MicroK8s Job"
)

type stackDestroyer interface {
	Destroy(context.Context, rms_test.Request) (rms_test.DestroyResult, error)
}

// Task removes the RMS test stack.
type Task struct {
	conf         types.Config
	client       stackDestroyer
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	return Task{conf: conf.Tasks.DestroyRmsTests, client: rms_test.NewClient(), workflowConf: conf}, nil
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("destroy-rms-tests skipped")
		return results, nil
	}
	if t.workflowConf.Global.Environment == tasks.EnvironmentMicrok8s {
		connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
			Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
		})
		if err != nil {
			return results, fmt.Errorf("connect to RMS MicroK8s host: %w", err)
		}
		defer dante_ssh.CloseClient(connection.Client)
		if err := dante_ssh.RequireClient(connection.Client); err != nil {
			return results, err
		}
		result, err := rms_test.NewMicroK8sClient(connection.Client).Destroy(t.conf.Namespace)
		results.DestroyRmsTests = &types.Result{
			Executed: result.Executed, Destroyed: result.Destroyed,
			ProjectName: result.ProjectName,
		}
		return results, err
	}
	result, err := t.client.Destroy(context.Background(), rms_test.Request{
		RuntimeDir:  t.conf.RuntimeDir,
		RMSPath:     t.conf.RMSPath,
		RMSRevision: t.conf.RMSRevision,
		RackProfile: t.conf.RackProfile,
		RackIndex:   t.conf.RackIndex,
		RackLabel:   t.conf.RackLabel,
		RackName:    t.conf.RackName,
		RackID:      t.conf.RackID,
		ProjectName: t.conf.ComposeProject,
		OutputDir:   t.conf.OutputDir,
		Timeout:     t.conf.Timeout,
	})
	results.DestroyRmsTests = &types.Result{
		Executed:        result.Executed,
		Destroyed:       result.Destroyed,
		ProjectName:     result.ProjectName,
		RuntimeManifest: result.RuntimeManifest,
		DestroyLog:      result.DestroyLog,
	}
	return results, err
}
