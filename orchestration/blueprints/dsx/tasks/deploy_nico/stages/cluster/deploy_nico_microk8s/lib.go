// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_microk8s

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/management"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/cluster/deploy_nico_microk8s/types"
)

const (
	stageName = "deploy-nico-microk8s"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the deploy-nico-microk8s stage: Installs or reuses MicroK8s
// with Multus networking on the remote NICo host. It records its result on
// prior.DeployNicoMicrok8s so later stages can consume it, and also returns
// it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DeployNicoMicrok8s, err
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
	sudoPassword := t.conf.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	managed := t.conf.MirageMode != nil && *t.conf.MirageMode
	var node *management.Config
	if managed {
		node = &t.conf.Management
		if err := t.conf.Management.Validate(t.workflowConf.K8s.KubeConfigPath); err != nil {
			return err
		}
		if _, err := management.Run(sshClient, t.conf.Management, "prepare"); err != nil {
			return err
		}
		sudoPassword = "" // Node commands execute as container-local root.
	} else if err := management.GuardLegacy(sshClient); err != nil {
		return err
	}
	result, err := nico_lab.NewClient(sshClient).DeployMicrok8s(nico_lab.Microk8sRequest{
		ManagementNode:      node,
		SudoPassword:        sudoPassword,
		InstallIfMissing:    t.conf.InstallIfMissing != nil && *t.conf.InstallIfMissing,
		Channel:             t.conf.Channel,
		RestartExisting:     t.conf.RestartExisting != nil && *t.conf.RestartExisting,
		BridgeNetfilter:     t.conf.BridgeNetfilter != nil && *t.conf.BridgeNetfilter,
		ProxyMode:           t.conf.ProxyMode,
		EnableDNS:           t.conf.EnableDNS != nil && *t.conf.EnableDNS,
		EnableHostpath:      t.conf.EnableHostpath != nil && *t.conf.EnableHostpath,
		EnsureSchedulable:   t.conf.EnsureSchedulable != nil && *t.conf.EnsureSchedulable,
		RaiseIPAMBlockLimit: t.conf.RaiseIPAMBlockLimit == nil || *t.conf.RaiseIPAMBlockLimit,
		InsecureRegistries:  t.conf.InsecureRegistries,
		KubeconfigPath:      t.conf.KubeconfigPath,
		WaitTimeoutSeconds:  t.conf.WaitTimeoutSeconds,
	})
	if err != nil {
		return err
	}
	prior.DeployNicoMicrok8s = &types.Result{
		Channel: result.Channel, ContainerRuntime: result.ContainerRuntime,
		KubeconfigPath: result.KubeconfigPath, Status: result.Status,
		CalicoAutodetectionMethod: result.CalicoAutodetectionMethod, CalicoNodeIP: result.CalicoNodeIP,
	}
	if managed {
		selected, err := management.Run(sshClient, t.conf.Management, "publish")
		if err != nil {
			return err
		}
		prior.DeployNicoMicrok8s.Management = selected
		prior.DeployNicoMicrok8s.KubeconfigPath = selected.RemoteConfig
	}
	return nil
}
