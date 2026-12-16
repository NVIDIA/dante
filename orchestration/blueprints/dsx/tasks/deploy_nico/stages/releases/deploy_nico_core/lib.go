// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_core

import (
	"context"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/releases/deploy_nico_core/types"
)

const (
	stageName = "deploy-nico-core"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the deploy-nico-core stage: Installs or upgrades the NICo Core
// Helm release. It records its result on prior.DeployNicoCore so later stages
// can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DeployNicoCore, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-nico-core skipped")
		return nil
	}
	if (t.conf.Manage == nil || *t.conf.Manage) && t.conf.Namespace != "" && t.conf.Namespace != "nico-system" && (t.conf.PostgreSQLCluster == "" || t.conf.PostgreSQLDatabase == "") {
		return fmt.Errorf("a separate Core namespace requires explicit postgresql_cluster and postgresql_database")
	}
	source, values := t.conf.SourcePath, t.conf.ValuesPath
	if prior.ConfigureNico != nil {
		if source == "" {
			source = prior.ConfigureNico.SourcePath
		}
		if values == "" {
			values = prior.ConfigureNico.Core
		}
	}
	conf := t.conf
	conf.ValuesPath = values
	imageDefaults := map[string]any{}
	if prior.BuildNicoImages != nil {
		imageDefaults = shared.BuildImageDefaults(
			shared.CoreImageRepository(prior.BuildNicoImages.Registry),
			prior.BuildNicoImages.Tag,
		)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow)).WithChartRegistry(t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults()))
	// A redeploy installs from the checkout's values file, not --reuse-values,
	// so anything wire-nico-event-bus set on the live release would be dropped
	// and nico-api would silently stop publishing to the event bus (this is
	// how the lab lost the integration once). Carry that wiring through.
	if preserved, err := eventbus.NICoEventBusValues(client, releaseName(conf.ReleaseName), releaseNamespace(conf.Namespace)); err != nil {
		return err
	} else if len(preserved) > 0 {
		conf.Values = withPreservedValues(conf.Values, preserved)
		log.Notice("deploy-nico-core: carrying nico-api's event-bus wiring through the upgrade (set by wire-nico-event-bus)")
	}
	requiredNamespaces := []string{"forge-system"}
	if conf.Namespace != "" && conf.Namespace != "nico-system" {
		requiredNamespaces = nil
	}
	result, err := shared.DeployWith(client, conf.Config, source, values, shared.Defaults{
		Phase: stageName, RelativeChart: "helm", RelativeValues: "helm-prereqs/values/nico-core.yaml",
		Release: "nico", Namespace: "nico-system",
		RequiredNamespaces: requiredNamespaces,
		Values:             imageDefaults,
	}, func(req nico.ChartRequest) (nico.PhaseResult, error) {
		if err := client.WaitForPostgreSQLWritable(nico.PostgreSQLReadinessRequest{Namespace: conf.PostgreSQLNamespace, ClusterName: conf.PostgreSQLCluster, Database: conf.PostgreSQLDatabase}); err != nil {
			return nico.PhaseResult{}, err
		}
		if conf.DevlabDPFAccess != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			access := *conf.DevlabDPFAccess
			if access.NetworkImage == "" && prior.BuildNicoSimulatorImages != nil {
				access.NetworkImage = prior.BuildNicoSimulatorImages.NetworkImage
			}
			dryRun := danteexec.DefaultExecMode == "dry-run"
			config := t.workflowConf.GetKubeConfig(prior.Workflow)
			site := devlab.Client{Kube: kube.NewRemote(sshClient, config, dryRun), DryRun: dryRun}
			charts := devlab.ChartClient{SSH: sshClient, Kubeconfig: config, DryRun: dryRun}
			if err := site.PrepareDPFAccess(ctx, access, charts); err != nil {
				return nico.PhaseResult{}, fmt.Errorf("prepare DevLab DPF access before NICo Core: %w", err)
			}
		}
		if bootstrap := conf.DevlabCredentials; bootstrap.Enabled != nil && *bootstrap.Enabled {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			dryRun := danteexec.DefaultExecMode == "dry-run"
			site := devlab.Client{Kube: kube.NewRemote(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow), dryRun), DryRun: dryRun}
			if err := site.EnsureSiteCredentials(ctx, bootstrap.VaultTokenNamespace, bootstrap.VaultTokenSecret, bootstrap.VaultNamespace, bootstrap.VaultPod, bootstrap.UEFISecretNamespace, "", bootstrap.InitialUEFISecret); err != nil {
				return nico.PhaseResult{}, fmt.Errorf("prepare DevLab site credentials before NICo Core: %w", err)
			}
		}
		return client.DeployChart(req)
	})
	if err != nil {
		return err
	}
	if conf.Manage == nil || *conf.Manage {
		if err := client.ReloadReleaseConfig(releaseNamespace(conf.Namespace), releaseName(conf.ReleaseName)); err != nil {
			return err
		}
	}
	prior.DeployNicoCore = &result
	return nil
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
