// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_prerequisites

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/dpf/deploy_nico_prerequisites/types"
)

func prerequisitesEnvironment(config types.Config) map[string]string {
	environment := make(map[string]string, len(config.Environment)+3)
	for key, value := range config.Environment {
		environment[key] = value
	}
	if config.DPF.Enabled != nil && *config.DPF.Enabled {
		// Standalone deploy-dpf may already own the operator and tenant cluster.
		if environment["NICO_SKIP_DPF"] == "" {
			environment["NICO_SKIP_DPF"] = "false"
		}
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
	stageName = "deploy-nico-prerequisites"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the deploy-nico-prerequisites stage: Deploys or reuses the
// ordered storage, PostgreSQL, MetalLB, PKI, Vault, and External Secrets
// prerequisites for NICo. It records its result on
// prior.DeployNicoPrerequisites so later stages can consume it, and also
// returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DeployNicoPrerequisites, err
}

// withPreparedDPFNetwork fills an unset DPU interface or cluster address from
// the prepare-nico-dpf result. It reads that result only when a value is
// unset: deploy-nico runs this stage beside prepare-nico-dpf with both values
// passed in, and prepare-nico-dpf is then still writing its result.
func withPreparedDPFNetwork(conf types.Config, prior *stages.Results) types.Config {
	if conf.DPF.Enabled == nil || !*conf.DPF.Enabled {
		return conf
	}
	if conf.DPF.DPUInterface != "" && conf.DPF.DPUClusterVIP != "" {
		return conf
	}
	prepared := prior.PrepareNicoDpf
	if prepared == nil {
		return conf
	}
	if conf.DPF.DPUInterface == "" {
		conf.DPF.DPUInterface = prepared.DPUInterface
	}
	if conf.DPF.DPUClusterVIP == "" {
		conf.DPF.DPUClusterVIP = prepared.DPUClusterVIP
	}
	return conf
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-nico-prerequisites skipped")
		return nil
	}
	sourcePath := t.conf.SourcePath
	if sourcePath == "" && prior.ConfigureNico != nil {
		sourcePath = prior.ConfigureNico.SourcePath
	}
	if sourcePath == "" {
		return fmt.Errorf("deploy-nico-prerequisites requires source_path or configure-nico results")
	}
	manage := t.conf.Manage == nil || *t.conf.Manage
	conf := withPreparedDPFNetwork(t.conf, prior)
	if manage {
		sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
		if err != nil {
			return err
		}
		defer closeSSH()
		_, err = nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow)).WithChartRegistry(t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults())).DeployPrerequisites(nico.PrerequisitesRequest{
			Releases:                t.conf.Releases,
			SourcePath:              sourcePath,
			Environment:             prerequisitesEnvironment(conf),
			ExtraArgs:               t.conf.ExtraArgs,
			ChartDownloadAttempts:   t.conf.ChartDownloadAttempts,
			ChartDownloadRetryDelay: t.conf.ChartDownloadRetryDelay,
		})
		if err != nil {
			return err
		}
	} else {
		log.Notice("Reusing DSX-managed NICo prerequisites")
	}
	prior.DeployNicoPrerequisites = &types.Result{SourcePath: sourcePath, Managed: manage}
	return nil
}
