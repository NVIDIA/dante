// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_microk8s

import (
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/management"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/cluster/destroy_nico_microk8s/types"
)

const (
	stageName = "destroy-nico-microk8s"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the destroy-nico-microk8s stage: Resets the Dante-owned remote
// MicroK8s cluster and optionally removes its snap. It records its result on
// prior.DestroyNicoMicrok8s so later stages can consume it, and also returns
// it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DestroyNicoMicrok8s, err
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
	if t.conf.MirageMode != nil && *t.conf.MirageMode {
		if err := t.conf.Management.Validate(t.workflowConf.K8s.KubeConfigPath); err != nil {
			return err
		}
		if t.conf.Confirm == nil || !*t.conf.Confirm {
			return fmt.Errorf("management teardown requires confirm")
		}
		action := "retain"
		if t.conf.DeleteStorage != nil && *t.conf.DeleteStorage {
			action = "delete"
		}
		selected, err := management.Run(sshClient, t.conf.Management, action)
		if err == nil {
			prior.DestroyNicoMicrok8s = &types.Result{Management: selected}
		}
		return err
	}
	sudoPassword := t.conf.SudoPassword
	if sudoPassword == "" {
		sudoPassword = t.workflowConf.SSH.Password
	}
	result, err := nico_lab.NewClient(sshClient).DestroyMicrok8s(nico_lab.DestroyMicrok8sRequest{
		SudoPassword: sudoPassword,
		Confirm:      t.conf.Confirm != nil && *t.conf.Confirm,
		Reset:        t.conf.Reset != nil && *t.conf.Reset,
		RemoveSnap:   t.conf.RemoveSnap != nil && *t.conf.RemoveSnap,
	})
	if err != nil {
		return err
	}
	prior.DestroyNicoMicrok8s = &types.Result{Reset: result.Reset, SnapRemoved: result.SnapRemoved}
	return nil
}
