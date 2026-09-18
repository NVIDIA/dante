// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_core

import (
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_core/types"
)

const (
	TaskName    = "deploy-nico-core"
	Description = "Installs or upgrades the NICo Core Helm release"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployNicoCore, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-nico-core skipped")
		return r, nil
	}
	source, values := t.conf.SourcePath, t.conf.ValuesPath
	if r.ConfigureNico != nil {
		if source == "" {
			source = r.ConfigureNico.SourcePath
		}
		if values == "" {
			values = r.ConfigureNico.Core
		}
	}
	conf := t.conf
	conf.ValuesPath = values
	imageDefaults := map[string]any{}
	if r.BuildNicoImages != nil {
		imageDefaults = shared.BuildImageDefaults(
			shared.CoreImageRepository(r.BuildNicoImages.Registry),
			r.BuildNicoImages.Tag,
		)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	// A redeploy installs from the checkout's values file, not --reuse-values,
	// so anything wire-nico-event-bus set on the live release would be dropped
	// and nico-api would silently stop publishing to the event bus (this is
	// how the lab lost the integration once). Carry that wiring through.
	if preserved, err := eventbus.NICoEventBusValues(client, releaseName(conf.ReleaseName), releaseNamespace(conf.Namespace)); err != nil {
		return r, err
	} else if len(preserved) > 0 {
		conf.Values = withPreservedValues(conf.Values, preserved)
		log.Notice("deploy-nico-core: carrying nico-api's event-bus wiring through the upgrade (set by wire-nico-event-bus)")
	}
	result, err := shared.DeployWith(client, conf, source, values, shared.Defaults{
		Phase: TaskName, RelativeChart: "helm", RelativeValues: "helm-prereqs/values/nico-core.yaml",
		Release: "nico", Namespace: "nico-system",
		RequiredNamespaces: []string{"forge-system"},
		Values:             imageDefaults,
	}, func(req nico.ChartRequest) (nico.PhaseResult, error) {
		if err := client.WaitForPostgreSQLWritable(nico.PostgreSQLReadinessRequest{}); err != nil {
			return nico.PhaseResult{}, err
		}
		return client.DeployChart(req)
	})
	if err != nil {
		return r, err
	}
	r.DeployNicoCore = &result
	return r, nil
}

func releaseName(configured string) string {
	if configured != "" {
		return configured
	}
	return "nico"
}

func releaseNamespace(configured string) string {
	if configured != "" {
		return configured
	}
	return "nico-system"
}

// withPreservedValues returns a copy of the task's values with preserved
// nested values merged in. Nested maps merge over the task's dotted keys in
// the Helm client, so a configured `nico-api.<other>` key and the preserved
// `nico-api` map coexist; an explicitly configured nico-api key of the same
// name wins over the preserved one.
func withPreservedValues(configured, preserved map[string]any) map[string]any {
	out := make(map[string]any, len(configured)+len(preserved))
	for k, v := range configured {
		out[k] = v
	}
	for k, v := range preserved {
		preservedMap, ok := v.(map[string]any)
		if !ok {
			if _, exists := out[k]; !exists {
				out[k] = v
			}
			continue
		}
		merged := map[string]any{}
		for pk, pv := range preservedMap {
			merged[pk] = pv
		}
		if existing, ok := out[k].(map[string]any); ok {
			for ek, ev := range existing {
				merged[ek] = ev
			}
		}
		for dotted, dv := range configured {
			if strings.HasPrefix(dotted, k+".") {
				merged[strings.TrimPrefix(dotted, k+".")] = dv
			}
		}
		out[k] = merged
	}
	return out
}
