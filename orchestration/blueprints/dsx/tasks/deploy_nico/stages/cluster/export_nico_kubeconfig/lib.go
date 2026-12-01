// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package export_nico_kubeconfig

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/management"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/cluster/export_nico_kubeconfig/types"
)

const (
	stageName = "export-nico-kubeconfig"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the export-nico-kubeconfig stage: Securely exports the remote
// NICo MicroK8s kubeconfig into the current DANTE run report. It records its
// result on prior.ExportNicoKubeconfig so later stages can consume it, and
// also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.ExportNicoKubeconfig, err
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
	managedPath := ""
	if s := prior.DeployNicoMicrok8s; s != nil && s.Management != nil {
		managedPath = s.Management.RemoteConfig
	}
	if management.IsSelected(t.workflowConf.K8s.KubeConfigPath) && managedPath != t.workflowConf.K8s.KubeConfigPath {
		return fmt.Errorf("selected management kubeconfig disagrees with the cluster checkpoint")
	}
	result, err := nico_lab.NewClient(sshClient).ExportMicrok8sKubeconfig(nico_lab.KubeconfigExportRequest{
		ManagedPath:  managedPath,
		SudoPassword: sudoPassword,
		OutputPath:   t.conf.OutputPath,
	})
	if err != nil {
		return err
	}
	prior.ExportNicoKubeconfig = &types.Result{
		OutputPath:     result.OutputPath,
		CurrentContext: result.CurrentContext,
		Server:         result.Server,
	}
	log.Notice("NICo kubeconfig exported", "output_path", result.OutputPath, "context", result.CurrentContext, "server", result.Server)
	return nil
}
