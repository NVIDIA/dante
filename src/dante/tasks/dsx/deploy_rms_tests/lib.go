// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_rms_tests

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_test"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_rms_tests/types"
)

const (
	TaskName    = "deploy-rms-tests"
	Description = "Deploys the RMS test runtime or publishes MicroK8s test images"
)

type stackDeployer interface {
	Deploy(context.Context, rms_test.Request) (rms_test.DeployResult, error)
}

// Task prepares the RMS test runtime for the selected environment.
type Task struct {
	conf         types.Config
	client       stackDeployer
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	return Task{conf: conf.Tasks.DeployRmsTests, client: rms_test.NewClient(), workflowConf: conf}, nil
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-rms-tests skipped")
		return results, nil
	}
	if t.workflowConf.Global.Environment == tasks.EnvironmentMicrok8s {
		result, err := t.publishMicroK8s()
		results.DeployRmsTests = result
		return results, err
	}
	result, err := t.client.Deploy(context.Background(), rms_test.Request{
		ImageRegistry:   t.conf.ImageRegistry.WithDefaults(t.workflowConf.ImageRegistryDefaults()),
		DanteSourcePath: t.conf.DanteSourcePath, DeviceSourcePath: t.conf.DeviceSourcePath, DeviceRevision: t.conf.DeviceRevision, Platform: t.conf.Platform,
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
	results.DeployRmsTests = &types.Result{
		Executed:        result.Executed,
		Deployed:        result.Deployed,
		ProjectName:     result.ProjectName,
		RuntimeManifest: result.RuntimeManifest,
		DeployLog:       result.DeployLog,
		DiagnosticsLog:  result.DiagnosticsLog,
	}
	return results, err
}

func (t Task) publishMicroK8s() (*types.Result, error) {
	connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return nil, fmt.Errorf("connect to RMS MicroK8s host: %w", err)
	}
	defer dante_ssh.CloseClient(connection.Client)
	if err := dante_ssh.RequireClient(connection.Client); err != nil {
		return nil, err
	}
	result, err := rms_test.NewMicroK8sClient(connection.Client).Publish(context.Background(), rms_test.MicroK8sPublishRequest{
		ImageRegistry: t.conf.ImageRegistry.WithDefaults(t.workflowConf.ImageRegistryDefaults()), Platform: t.conf.Platform,
		RuntimeDir:       t.conf.RuntimeDir,
		DanteSourcePath:  t.conf.DanteSourcePath,
		DeviceSourcePath: t.conf.DeviceSourcePath,
		DeviceRevision:   t.conf.DeviceRevision,
		Timeout:          t.conf.Timeout,
	})
	return &types.Result{
		Executed:       result.Executed,
		Published:      result.Published,
		RuntimeSHA256:  result.RuntimeSHA256,
		DeviceRevision: result.DeviceRevision,
		DeviceImage:    result.DeviceImage,
		RunnerImage:    result.RunnerImage,
	}, err
}
