// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package destroy_mirage

import (
	"context"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/management"
	target "github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/dsx/destroy_mirage/types"
	"reflect"
	"time"
)

const TaskName = "destroy-mirage"
const Description = "Detaches the Mirage runtime and unpublishes its device endpoints for a warm redeploy"

type Task struct{ workflow tasks.WorkflowConfig }

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) { return &Task{c}, nil }
func (t Task) GetName() string                            { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	c := t.workflow.Tasks.DestroyMirage
	if c.Skip != nil && *c.Skip {
		return r, nil
	}
	var targetConfig *management.Config
	if c.Management.Configured() {
		targetConfig = &c.Management
	}
	if management.IsSelected(t.workflow.K8s.KubeConfigPath) != (targetConfig != nil) {
		return r, fmt.Errorf("Mirage cleanup placement mismatch")
	}
	if targetConfig != nil {
		if err := c.Management.Validate(t.workflow.K8s.KubeConfigPath); err != nil {
			return r, err
		}
	}
	managed, err := management.Inspect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, targetConfig)
	if err != nil {
		return r, err
	}
	if managed != nil && managed.SkipApplications() {
		// This stage preceded the checkpointed final cluster teardown.
		return r, nil
	}
	dest := c.Target
	if r.DeployMirage != nil {
		if dest != (target.Target{}) && dest != r.DeployMirage.Target {
			return r, fmt.Errorf("explicit destroy target differs from deploy-mirage checkpoint")
		}
		dest = r.DeployMirage.Target
		if c.Router.Name != "" && !reflect.DeepEqual(c.Router, r.DeployMirage.Router) {
			return r, fmt.Errorf("router differs from deployment checkpoint")
		}
		c.Router = r.DeployMirage.Router
		if r.DeployMirage.ChartNamespace != "" {
			if c.ChartNamespace != "" && c.ChartNamespace != r.DeployMirage.ChartNamespace {
				return r, fmt.Errorf("chart namespace differs from deployment checkpoint")
			}
			c.ChartNamespace = r.DeployMirage.ChartNamespace
		}
	}
	if c.TimeoutSeconds < 1 || c.TimeoutSeconds > 7200 {
		return r, fmt.Errorf("timeout_seconds must be in 1..7200")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	dry := danteexec.DefaultExecMode == "dry-run"
	if err := mirage.ValidateRouter(dest.Name, c.Router); err != nil {
		return r, err
	}
	removeWorkers := c.RemoveWorkers != nil && *c.RemoveWorkers
	if removeWorkers && len(c.Router.Workers) == 0 {
		return r, fmt.Errorf("remove_workers requires the explicit router worker list")
	}
	router := mirage.RouterClient{DryRun: dry}
	client := mirage.Client{DryRun: dry}
	if !dry {
		ssh, closeSSH, err := connection.Connect(t.workflow.SSH, t.workflow.Global.WorkspaceDir, TaskName)
		if err != nil {
			return r, err
		}
		defer closeSSH()
		router.SSH = ssh
		client.Kube = kube.NewRemote(ssh, t.workflow.GetKubeConfig(r), false)
	}
	if err := client.Detach(ctx, dest); err != nil {
		return r, err
	}
	if c.ChartNamespace != "" {
		charts := mirage.ChartClient{SSH: router.SSH, Kubeconfig: t.workflow.GetKubeConfig(r), DryRun: dry}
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
	r.DestroyMirage = &types.Result{SiteID: dest.SiteID, Planned: dry, Detached: !dry}
	return r, nil
}
