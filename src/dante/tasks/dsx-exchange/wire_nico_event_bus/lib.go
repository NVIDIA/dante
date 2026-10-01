// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package wire_nico_event_bus

import (
	"fmt"
	"path"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	deploy_nico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	types "github.com/nvidia/dante/src/dante/tasks/dsx-exchange/wire_nico_event_bus/types"
)

const (
	TaskName    = "wire-nico-event-bus"
	Description = "Connects nico-api's [dsx_exchange_event_bus] publisher to the event bus: seeds the carbide-event-bus client credential into Vault, syncs it into nico-system, and upgrades the NICo release with nico-api.dsxExchangeEventBusConfig, then proves the auth-callout authorizes NICo"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.WireNicoEventBus, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

// deployNicoResults returns the deploy-nico stage results recorded earlier in
// the same run, or an empty set when deploy-nico did not run.
func deployNicoResults(r tasks.WorkflowResults) deploy_nico.Result {
	if r.DeployNico == nil {
		return deploy_nico.Result{}
	}
	return *r.DeployNico
}

// chartPath resolves the NICo chart from the task config or, in the same run,
// from deploy-nico's deploy-nico-core or configure-nico stage result.
func (t Task) chartPath(r tasks.WorkflowResults) (string, error) {
	if p := strings.TrimSpace(t.conf.ChartPath); p != "" {
		return p, nil
	}
	nicoResults := deployNicoResults(r)
	if nicoResults.DeployNicoCore != nil && strings.TrimSpace(nicoResults.DeployNicoCore.ChartPath) != "" {
		return nicoResults.DeployNicoCore.ChartPath, nil
	}
	source := strings.TrimSpace(t.conf.SourcePath)
	if source == "" && nicoResults.ConfigureNico != nil {
		source = nicoResults.ConfigureNico.SourcePath
	}
	if source == "" {
		return "", fmt.Errorf("%s requires source_path or chart_path (or deploy-nico-core / configure-nico results in the same run)", TaskName)
	}
	return path.Join(source, "helm"), nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	chart, err := t.chartPath(r)
	if err != nil {
		return r, err
	}
	release, namespace := t.conf.ReleaseName, t.conf.Namespace
	if core := deployNicoResults(r).DeployNicoCore; core != nil {
		if release == "" {
			release = core.Release
		}
		if namespace == "" {
			namespace = core.Namespace
		}
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	registry := t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults())
	if t.conf.ChartPath != "" {
		registry = registry.WithoutReferences(t.conf.ChartPath)
	}
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithChartRegistry(registry)
	result, err := eventbus.WireNICo(client, eventbus.WireNICoRequest{
		ChartPath: chart, Release: release, Namespace: namespace,
		ClientID: t.conf.ClientID, MQTTEndpoint: t.conf.MQTTEndpoint, MQTTPort: t.conf.MQTTPort,
		TimeoutSeconds: t.conf.TimeoutSeconds,
	})
	if err != nil {
		return r, err
	}
	log.Notice(TaskName+": nico-api publishes to the event bus",
		"client", result.ClientID, "mqtt", fmt.Sprintf("%s:%d", result.MQTTEndpoint, result.MQTTPort),
		"release", result.Release+"/"+result.Namespace, "changed", result.Changed)
	r.WireNicoEventBus = &types.Result{
		Wired: true, Changed: result.Changed, ClientID: result.ClientID,
		MQTTEndpoint: result.MQTTEndpoint, MQTTPort: result.MQTTPort,
		Release: result.Release, Namespace: result.Namespace,
	}
	return r, nil
}
