// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_rest

import (
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/nico"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_rest/types"
	shared "github.com/nvidia/dante/src/dante/tasks/dsx/nico_chart"
	"github.com/nvidia/dante/src/dante/tasks/dsx/nico_remote"
)

const (
	TaskName    = "deploy-nico-rest"
	Description = "Installs or upgrades the NICo REST control-plane Helm release"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoRest, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-nico-rest skipped")
		return r, nil
	}
	source, values := t.conf.SourcePath, t.conf.ValuesPath
	if r.ConfigureNico != nil {
		if source == "" {
			source = r.ConfigureNico.SourcePath
		}
		if values == "" {
			values = r.ConfigureNico.REST
		}
	}
	conf := t.conf
	conf.Config.ValuesPath = values
	sshClient, closeSSH, err := nico_remote.Connect(t.workflowConf, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	manage := conf.Manage == nil || *conf.Manage
	if manage && (t.conf.BootstrapDependencies == nil || *t.conf.BootstrapDependencies) {
		keycloak := t.conf.KeycloakEnabled == nil || *t.conf.KeycloakEnabled
		if _, err := client.BootstrapREST(nico.RESTBootstrapRequest{SourcePath: source, KeycloakEnabled: keycloak}); err != nil {
			return r, err
		}
	}
	result, err := shared.DeployWith(client, conf.Config, source, values, shared.Defaults{
		Phase: TaskName, RelativeChart: "helm/rest/nico-rest",
		RelativeValues: "helm-prereqs/values/nico-rest.yaml",
		Release:        "nico-rest", Namespace: "nico-rest",
	}, func(request nico.ChartRequest) (nico.PhaseResult, error) {
		return client.DeployREST(nico.RESTRequest{
			ChartRequest:       request,
			DirectPodEndpoints: t.conf.DirectPodEndpoints != nil && *t.conf.DirectPodEndpoints,
		})
	})
	if err != nil {
		return r, err
	}
	r.DeployNicoRest = &result
	return r, nil
}
