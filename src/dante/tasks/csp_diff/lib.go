// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package csp_diff

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/csp_diff/types"
)

const (
	IACModule   = "k8s_deployment"
	TaskName    = "csp-diff"
	Description = "Gets Terraform plan diff for CSP infrastructure"
)

type Task struct {
	conf         types.Config
	clients      tasks.ClientConfig
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		conf:         conf.Tasks.CspDiff,
		clients:      conf.Clients(),
		workflowConf: conf,
	}
	switch conf.Global.Environment {
	case tasks.EnvironmentAKS:
	case tasks.EnvironmentMicrok8s:
	default:
		t.conf.Skip = true
		log.Notice(fmt.Sprintf("CspDiff not implemented for environment %s", t.workflowConf.Global.Environment))
	}
	return t, nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: CspDiff skipped")
		return r, nil
	}
	switch t.workflowConf.Global.Environment {
	case tasks.EnvironmentAKS:
		return t.getAKSDiff(r)
	case tasks.EnvironmentMicrok8s:
		// TODO acwrenn
		// What could we return here?
		r.CspDiff = &types.Result{}
		return r, nil
	default:
		return r, fmt.Errorf("CspDiff not supported for environment %s", t.workflowConf.Global.Environment)
	}
}

func (t Task) getAKSDiff(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	tc, err := tofu.NewClient(t.clients.Tofu)
	if err != nil {
		return r, err
	}
	out, err := tc.Plan(tofu.PlanRequest{
		Module: "k8s_deployment/azure",
		Args: map[string]any{
			"cluster_name":         t.conf.AKS.ClusterName,
			"region":               t.clients.AKS.Location,
			"resource_owner_email": t.conf.ResourceOwnerEmail,
			"dns_base_domain":      t.conf.AKS.BaseDomain,
			"subscription_id":      t.clients.AKS.SubscriptionID,
			"resource_group_name":  t.clients.AKS.ResourceGroup,
		},
	})
	if err != nil {
		return r, fmt.Errorf("failed to get AKS diff: %w", err)
	}
	log.Notice("OK: Get AKS diff")
	r.CspDiff = &types.Result{
		RawDiff: string(out),
	}
	return r, nil
}

func (t Task) GetName() string {
	return TaskName
}
