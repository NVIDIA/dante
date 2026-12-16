// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_rms

import (
	"context"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_deploy"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_rms/types"
)

const (
	TaskName    = "deploy-rms"
	Description = "Builds or selects a pinned RMS image and installs its authoritative Helm chart"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return Task{conf: c.Tasks.DeployRms, workflowConf: c}, nil
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-rms skipped")
		return results, nil
	}
	req := t.request(results)
	if err := rms_deploy.ValidateRequest(req); err != nil {
		return results, err
	}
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
	// This client runs on the SSH target. GetKubeConfig may return a local
	// report/workspace file; only the explicit remote path belongs here.
	result, err := rms_deploy.NewClient(connection.Client, t.workflowConf.K8s.KubeConfigPath).Deploy(context.Background(), req)
	results.DeployRms = &result
	return results, err
}

func (t Task) request(results tasks.WorkflowResults) rms_deploy.Request {
	repository, tag := t.conf.ImageRepository, t.conf.ImageTag
	if repository == "" && tag == "" && t.conf.SourcePath == "" && t.conf.Revision == "" && results.DeployNico != nil && results.DeployNico.BuildNicoSimulatorImages != nil {
		image := results.DeployNico.BuildNicoSimulatorImages.RMSImage
		if split := strings.LastIndex(image, ":"); split > strings.LastIndex(image, "/") {
			repository, tag = image[:split], image[split+1:]
		}
	}
	registry := t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults())
	if t.conf.ChartPath != "" {
		registry = registry.WithoutReferences(t.conf.ChartPath)
	}
	return rms_deploy.Request{
		ChartRegistry: registry,
		ImageRegistry: t.conf.ImageRegistry.WithDefaults(t.workflowConf.ImageRegistryDefaults()),
		Repository:    t.conf.Repository, Revision: t.conf.Revision, SourcePath: t.conf.SourcePath,
		ChartPath: t.conf.ChartPath, ValuesPath: t.conf.ValuesPath, Values: t.conf.Values,
		ImageRepository: repository, ImageTag: tag, Namespace: t.conf.Namespace,
		Release: t.conf.Release, DatabaseMode: t.conf.DatabaseMode, ImagePullSecret: t.conf.ImagePullSecret,
		SwitchMTLS: t.conf.SwitchMTLS != nil && *t.conf.SwitchMTLS,
		Insecure:   t.conf.Insecure != nil && *t.conf.Insecure, WaitTimeoutSeconds: t.conf.WaitTimeoutSeconds,
	}
}
