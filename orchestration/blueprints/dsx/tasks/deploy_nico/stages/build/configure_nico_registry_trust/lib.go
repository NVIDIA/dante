// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package configure_nico_registry_trust

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/configure_nico_registry_trust/types"
)

const (
	stageName = "configure-nico-registry-trust"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the configure-nico-registry-trust stage: Installs explicit K3s
// registry transport or certificate trust on the current cluster node. It
// records its result on prior.ConfigureNicoRegistryTrust so later stages can
// consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.ConfigureNicoRegistryTrust, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	result, err := nico_lab.NewClient(sshClient).ConfigureRegistryTrust(nico_lab.RegistryTrustRequest{
		Endpoint: t.conf.Endpoint, Insecure: t.conf.Insecure != nil && *t.conf.Insecure,
		CAFile: t.conf.CAFile, TargetPath: t.conf.TargetPath,
		UseSudo:    t.conf.UseSudo == nil || *t.conf.UseSudo,
		RestartK3s: t.conf.RestartK3s != nil && *t.conf.RestartK3s,
	})
	if err != nil {
		return err
	}
	prior.ConfigureNicoRegistryTrust = &types.Result{Endpoint: result.Endpoint, TargetPath: result.TargetPath, Restarted: result.Restarted}
	return nil
}
