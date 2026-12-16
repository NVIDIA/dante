// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_site_agent

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_site_agent/types"
)

const (
	stageName = "deploy-nico-site-agent"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the deploy-nico-site-agent stage: Installs or upgrades the NICo
// REST site-agent Helm release. It records its result on
// prior.DeployNicoSiteAgent so later stages can consume it, and also returns
// it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DeployNicoSiteAgent, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-nico-site-agent skipped")
		return nil
	}
	if (t.conf.Manage == nil || *t.conf.Manage) && t.conf.Namespace != "" && t.conf.Namespace != "nico-rest" {
		if t.conf.PrepareDependencies == nil || *t.conf.PrepareDependencies || t.conf.CoreAddress == "" {
			return fmt.Errorf("a separate site namespace requires prepare_dependencies: false, an API-registered site_uuid, and an explicit core_address; the default bootstrap manages only nico-rest")
		}
	}
	source, values := t.conf.SourcePath, t.conf.ValuesPath
	if prior.ConfigureNico != nil {
		if source == "" {
			source = prior.ConfigureNico.SourcePath
		}
		if values == "" {
			values = prior.ConfigureNico.SiteAgent
		}
	}
	if values == "" && source != "" {
		values = filepath.Join(source, "helm-prereqs", "values", "nico-site-agent.yaml")
	}
	conf := t.conf
	conf.Config.ValuesPath = values
	imageDefaults := map[string]any{}
	if prior.BuildNicoImages != nil {
		imageDefaults = shared.BuildImageDefaults(prior.BuildNicoImages.Registry, prior.BuildNicoImages.Tag)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow)).WithChartRegistry(t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults()))
	chartPath := conf.ChartPath
	if chartPath == "" {
		chartPath = filepath.Join(source, "helm", "rest", "nico-rest-site-agent")
	}
	prerequisitesPath := filepath.Join(source, "helm-prereqs", "values.yaml")
	if prior.ConfigureNico != nil && prior.ConfigureNico.Prerequisites != "" {
		prerequisitesPath = prior.ConfigureNico.Prerequisites
	}
	siteUUID := conf.SiteUUID
	manage := conf.Manage == nil || *conf.Manage
	if manage && (conf.PrepareDependencies == nil || *conf.PrepareDependencies) {
		providerID, err := t.siteProvider(client, source, prior)
		if err != nil {
			return err
		}
		prepared, err := client.PrepareSiteAgent(nico.SiteAgentPreparationRequest{
			SourcePath: source, ChartPath: chartPath, ValuesPath: values, PrerequisitesPath: prerequisitesPath,
			SiteUUID: conf.SiteUUID, SiteName: conf.SiteName, Organization: conf.Organization, ProviderID: providerID,
		})
		if err != nil {
			return err
		}
		siteUUID = prepared.SiteUUID
	}
	if manage && siteUUID == "" {
		return fmt.Errorf("deploy-nico-site-agent requires site_uuid when prepare_dependencies is false")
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
		Phase: stageName, RelativeChart: "helm/rest/nico-rest-site-agent",
		RelativeValues: "helm-prereqs/values/nico-site-agent.yaml",
		Release:        "nico-rest-site-agent", Namespace: "nico-rest",
		Values: imageDefaults,
	}, func(req nico.ChartRequest) (nico.PhaseResult, error) {
		return client.DeploySiteAgentAt(req, conf.CoreAddress)
	})
	if err != nil {
		return err
	}
	prior.DeployNicoSiteAgent = &types.Result{Result: result, SiteUUID: siteUUID}
	return nil
}

// Use the same provider returned to workshop clients when the authenticated
// REST and Keycloak endpoints have been installed for this organization.
func (t stage) siteProvider(client nico.Client, source string, prior *stages.Results) (string, error) {
	settings := t.workflowConf.Global.Visualizer
	ui := report_visualizer.NormalizeNICoUIConfig(settings.NICoUI)
	endpoints := prior.DeployNicoRest
	if endpoints == nil || endpoints.RESTURL == "" || endpoints.KeycloakURL == "" ||
		ui.DevelopmentAuth.Enabled == nil || !*ui.DevelopmentAuth.Enabled || ui.Organization != t.conf.Organization {
		return "", nil
	}
	contract, err := client.LoadOpenAPIContract(source)
	if err != nil {
		return "", err
	}
	rest := report_visualizer.NormalizeNICoRESTProxyConfig(settings.NICoRESTProxy)
	keycloak := report_visualizer.NormalizeKeycloakProxyConfig(settings.KeycloakProxy)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(t.conf.TimeoutSeconds)*time.Second)
	defer cancel()
	session, ops, err := nico.NewLifecycleHTTPClient(nil, false).OpenInventoryFlow(ctx, nico.MachineFlowRequest{
		BaseURL:      "http://" + net.JoinHostPort(rest.LocalHost, fmt.Sprint(rest.LocalPort)),
		TokenURL:     "http://" + net.JoinHostPort(keycloak.LocalHost, fmt.Sprint(keycloak.LocalPort)) + ui.DevelopmentAuth.TokenPath,
		Organization: ui.Organization, ClientID: ui.DevelopmentAuth.ClientID, ClientSecret: ui.DevelopmentAuth.ClientSecret,
		OpenAPISpec: contract.Document, OpenAPISource: contract.Path, OpenAPIRevision: contract.Revision,
	})
	if err != nil {
		return "", fmt.Errorf("resolve site infrastructure provider through NICo REST: %w", err)
	}
	if session.IsDryRun() {
		return "", nil
	}
	for _, op := range ops {
		if op.ResourceType == "infrastructure-provider" && op.ResourceID != "" {
			return op.ResourceID, nil
		}
	}
	return "", fmt.Errorf("NICo REST returned no infrastructure provider ID for organization %q", ui.Organization)
}
