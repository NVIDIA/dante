// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package destroy_devlab

import (
	"context"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/management"
	target "github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/dsx/destroy_devlab/types"
	"reflect"
	"time"
)

const TaskName = "destroy-devlab"
const Description = "Detaches the Devlab runtime and unpublishes its device endpoints for a warm redeploy"

type Task struct{ workflow tasks.WorkflowConfig }

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) { return &Task{c}, nil }
func (t Task) GetName() string                            { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	c := t.workflow.Tasks.DestroyDevlab
	if c.Skip != nil && *c.Skip {
		return r, nil
	}
	var targetConfig *management.Config
	if c.Management.Configured() {
		targetConfig = &c.Management
	}
	if management.IsSelected(t.workflow.K8s.KubeConfigPath) != (targetConfig != nil) {
		return r, fmt.Errorf("Devlab cleanup placement mismatch")
	}
	if targetConfig != nil {
		if err := c.Management.Validate(t.workflow.K8s.KubeConfigPath); err != nil {
			return r, err
		}
	}
	if c.FinalizeRoot != "" {
		if r.DestroyDevlab == nil || r.DestroyDevlab.SiteID != c.SiteID || r.DestroyNico == nil || r.DestroyNico.DestroyNicoRegistry == nil {
			return r, fmt.Errorf("full cleanup requires the matching fleet and infrastructure teardown checkpoints")
		}
		if danteexec.DefaultExecMode == "dry-run" {
			return r, nil
		}
		client, closeSSH, err := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, TaskName)
		if err != nil {
			return r, err
		}
		defer closeSSH()
		if err := devlab.FinalizeFullDestroy(client, c.FinalizeRoot, c.RackBuilder, c.Name, c.Router.Workers, c.LegacyRackImages, c.RetireImageFingerprints); err != nil {
			return r, err
		}
		if targetConfig != nil {
			_, err = management.Run(client, *targetConfig, "purge")
		}
		return r, err
	}
	managed, err := management.Inspect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, targetConfig)
	if err != nil {
		return r, err
	}
	if managed != nil && managed.SkipApplications() {
		// Preserve the site binding required by the final host cleanup.
		r.DestroyDevlab = &types.Result{SiteID: c.SiteID, Planned: false, Detached: true}
		return r, nil
	}
	dest := c.Target
	if r.DeployDevlab != nil {
		if dest != (target.Target{}) && dest != r.DeployDevlab.Target {
			return r, fmt.Errorf("explicit destroy target differs from deploy-devlab checkpoint")
		}
		dest = r.DeployDevlab.Target
		if c.Router.Name != "" && !reflect.DeepEqual(c.Router, r.DeployDevlab.Router) {
			return r, fmt.Errorf("router differs from deployment checkpoint")
		}
		c.Router = r.DeployDevlab.Router
		if r.DeployDevlab.ChartNamespace != "" {
			if c.ChartNamespace != "" && c.ChartNamespace != r.DeployDevlab.ChartNamespace {
				return r, fmt.Errorf("chart namespace differs from deployment checkpoint")
			}
			c.ChartNamespace = r.DeployDevlab.ChartNamespace
		}
	}
	if c.TimeoutSeconds < 1 || c.TimeoutSeconds > 7200 {
		return r, fmt.Errorf("timeout_seconds must be in 1..7200")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	dry := danteexec.DefaultExecMode == "dry-run"
	if err := devlab.ValidateRouter(dest.Name, c.Router); err != nil {
		return r, err
	}
	removeWorkers := c.RemoveWorkers != nil && *c.RemoveWorkers
	if removeWorkers && len(c.Router.Workers) == 0 {
		return r, fmt.Errorf("remove_workers requires the explicit router worker list")
	}
	router := devlab.RouterClient{DryRun: dry}
	client := devlab.Client{DryRun: dry}
	if !dry {
		ssh, closeSSH, err := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, TaskName)
		if err != nil {
			return r, err
		}
		defer closeSSH()
		router.SSH = ssh
		client.Kube = kube.NewRemote(ssh, t.workflow.GetKubeConfig(r), false)
	}
	if err := client.DetachForPlacement(ctx, dest, managed != nil); err != nil {
		return r, err
	}
	if c.ChartNamespace != "" {
		charts := devlab.ChartClient{SSH: router.SSH, Kubeconfig: t.workflow.GetKubeConfig(r), DryRun: dry}
		if err := charts.Detach(ctx, dest.Name, c.ChartNamespace); err != nil {
			return r, err
		}
	}
	if err := router.Destroy(ctx, dest.Name, c.Router); err != nil {
		return r, err
	}
	if removeWorkers {
		if err := router.RetireWorkers(ctx, dest.Name, c.Router); err != nil {
			return r, err
		}
	}
	r.DestroyDevlab = &types.Result{SiteID: dest.SiteID, Planned: dry, Detached: !dry}
	return r, nil
}
