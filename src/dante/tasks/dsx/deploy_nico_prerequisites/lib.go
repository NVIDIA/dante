// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_prerequisites

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_prerequisites/types"
)

func prerequisitesEnvironment(config types.Config) map[string]string {
	environment := make(map[string]string, len(config.Environment)+3)
	for key, value := range config.Environment {
		environment[key] = value
	}
	if config.DPF.Enabled != nil && *config.DPF.Enabled {
		environment["NICO_SKIP_DPF"] = "false"
		if config.DPF.DPUInterface != "" {
			environment["NICO_DPF_DPU_INTERFACE"] = config.DPF.DPUInterface
		}
		if config.DPF.DPUClusterVIP != "" {
			environment["NICO_DPF_DPU_CLUSTER_VIP"] = config.DPF.DPUClusterVIP
		}
	} else {
		environment["NICO_SKIP_DPF"] = "true"
	}
	return environment
}

const (
	TaskName    = "deploy-nico-prerequisites"
	Description = "Deploys or reuses the ordered storage, PostgreSQL, MetalLB, PKI, Vault, and External Secrets prerequisites for NICo"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoPrerequisites, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-nico-prerequisites skipped")
		return r, nil
	}
	sourcePath := t.conf.SourcePath
	if sourcePath == "" && r.ConfigureNico != nil {
		sourcePath = r.ConfigureNico.SourcePath
	}
	if sourcePath == "" {
		return r, fmt.Errorf("deploy-nico-prerequisites requires source_path or configure-nico results")
	}
	manage := t.conf.Manage == nil || *t.conf.Manage
	conf := t.conf
	if conf.DPF.Enabled != nil && *conf.DPF.Enabled && r.PrepareNicoDpf != nil {
		if conf.DPF.DPUInterface == "" {
			conf.DPF.DPUInterface = r.PrepareNicoDpf.DPUInterface
		}
		if conf.DPF.DPUClusterVIP == "" {
			conf.DPF.DPUClusterVIP = r.PrepareNicoDpf.DPUClusterVIP
		}
	}
	if manage {
		sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
		if err != nil {
			return r, err
		}
		defer closeSSH()
		_, err = nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).DeployPrerequisites(nico.PrerequisitesRequest{
			SourcePath:              sourcePath,
			Environment:             prerequisitesEnvironment(conf),
			ExtraArgs:               t.conf.ExtraArgs,
			ChartDownloadAttempts:   t.conf.ChartDownloadAttempts,
			ChartDownloadRetryDelay: t.conf.ChartDownloadRetryDelay,
		})
		if err != nil {
			return r, err
		}
	} else {
		log.Notice("Reusing DSX-managed NICo prerequisites")
	}
	r.DeployNicoPrerequisites = &types.Result{SourcePath: sourcePath, Managed: manage}
	return r, nil
}
