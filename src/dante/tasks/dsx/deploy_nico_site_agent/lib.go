// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_site_agent

import (
	"fmt"
	"path/filepath"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_site_agent/types"
)

const (
	TaskName    = "deploy-nico-site-agent"
	Description = "Installs or upgrades the NICo REST site-agent Helm release"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoSiteAgent, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-nico-site-agent skipped")
		return r, nil
	}
	if (t.conf.Manage == nil || *t.conf.Manage) && t.conf.Namespace != "" && t.conf.Namespace != "nico-rest" {
		if t.conf.PrepareDependencies == nil || *t.conf.PrepareDependencies || t.conf.CoreAddress == "" {
			return r, fmt.Errorf("a separate site namespace requires prepare_dependencies: false, an API-registered site_uuid, and an explicit core_address; the default bootstrap manages only nico-rest")
		}
	}
	source, values := t.conf.SourcePath, t.conf.ValuesPath
	if r.ConfigureNico != nil {
		if source == "" {
			source = r.ConfigureNico.SourcePath
		}
		if values == "" {
			values = r.ConfigureNico.SiteAgent
		}
	}
	if values == "" && source != "" {
		values = filepath.Join(source, "helm-prereqs", "values", "nico-site-agent.yaml")
	}
	conf := t.conf
	conf.Config.ValuesPath = values
	imageDefaults := map[string]any{}
	if r.BuildNicoImages != nil {
		imageDefaults = shared.BuildImageDefaults(r.BuildNicoImages.Registry, r.BuildNicoImages.Tag)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	chartPath := conf.ChartPath
	if chartPath == "" {
		chartPath = filepath.Join(source, "helm", "rest", "nico-rest-site-agent")
	}
	prerequisitesPath := filepath.Join(source, "helm-prereqs", "values.yaml")
	if r.ConfigureNico != nil && r.ConfigureNico.Prerequisites != "" {
		prerequisitesPath = r.ConfigureNico.Prerequisites
	}
	siteUUID := conf.SiteUUID
	manage := conf.Manage == nil || *conf.Manage
	if manage && (conf.PrepareDependencies == nil || *conf.PrepareDependencies) {
		prepared, err := client.PrepareSiteAgent(nico.SiteAgentPreparationRequest{
			SourcePath: source, ChartPath: chartPath, ValuesPath: values, PrerequisitesPath: prerequisitesPath,
			SiteUUID: conf.SiteUUID, SiteName: conf.SiteName, Organization: conf.Organization,
		})
		if err != nil {
			return r, err
		}
		siteUUID = prepared.SiteUUID
	}
	if manage && siteUUID == "" {
		return r, fmt.Errorf("deploy-nico-site-agent requires site_uuid when prepare_dependencies is false")
	}
	if conf.Values == nil {
		conf.Values = map[string]any{}
	}
	conf.Values["envConfig.CLUSTER_ID"] = siteUUID
	conf.Values["envConfig.TEMPORAL_SUBSCRIBE_NAMESPACE"] = siteUUID
	conf.Values["envConfig.TEMPORAL_SUBSCRIBE_QUEUE"] = "site"
	flowEnabled := conf.FlowEnabled == nil || *conf.FlowEnabled
	conf.Values["envConfig.FLOW_GRPC_ENABLED"] = flowEnabled
	result, err := shared.DeployWith(client, conf.Config, source, values, shared.Defaults{
		Phase: TaskName, RelativeChart: "helm/rest/nico-rest-site-agent",
		RelativeValues: "helm-prereqs/values/nico-site-agent.yaml",
		Release:        "nico-rest-site-agent", Namespace: "nico-rest",
		Values: imageDefaults,
	}, func(req nico.ChartRequest) (nico.PhaseResult, error) {
		return client.DeploySiteAgentAt(req, conf.CoreAddress)
	})
	if err != nil {
		return r, err
	}
	r.DeployNicoSiteAgent = &types.Result{Result: result, SiteUUID: siteUUID}
	return r, nil
}
