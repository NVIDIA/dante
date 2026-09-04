// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deregister_nico_machines

import (
	"context"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deregister_nico_machines/types"
)

const (
	TaskName    = "deregister-nico-machines"
	Description = "Deletes selected or explicitly all Expected Machines from one NICo Site without changing VMs, Multus, or the NICo control plane"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeregisterNicoMachines, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return results, nil
	}
	deregisterAll := t.conf.DeregisterAll != nil && *t.conf.DeregisterAll
	result := &types.Result{DeregisterAll: deregisterAll}
	results.DeregisterNicoMachines = result
	ids := configuredExpectedMachineIDs(t.conf, results)
	if !deregisterAll && len(ids) == 0 {
		result.Passed = true
		log.Notice("No NICo Expected Machines selected for deregistration")
		return results, nil
	}
	sourcePath := strings.TrimSpace(t.conf.SourcePath)
	if sourcePath == "" && results.ConfigureNico != nil {
		sourcePath = strings.TrimSpace(results.ConfigureNico.SourcePath)
	}
	if sourcePath == "" && results.CheckoutNicoSource != nil {
		sourcePath = strings.TrimSpace(results.CheckoutNicoSource.SourcePath)
	}
	if sourcePath == "" {
		return results, fmt.Errorf("%s requires source_path or a configure-nico/checkout-nico-source result", TaskName)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return results, err
	}
	defer closeSSH()
	remoteNICo := nico.NewRemoteClient(sshClient, "")
	closeForwards, err := t.ensureEndpointForwards(sshClient, remoteNICo)
	if err != nil {
		return results, err
	}
	defer closeForwards()
	contract, err := remoteNICo.LoadOpenAPIContract(sourcePath)
	if err != nil {
		return results, fmt.Errorf("load deployed NICo OpenAPI contract: %w", err)
	}
	request, err := t.machineFlowRequest(contract)
	if err != nil {
		return results, err
	}
	httpClient := nico.NewLifecycleHTTPClient(nil, t.conf.APIInsecureSkipVerify != nil && *t.conf.APIInsecureSkipVerify)
	session, operations, err := httpClient.OpenMachineFlow(context.Background(), request)
	for _, operation := range operations {
		appendOperation(result, operation)
	}
	if err != nil {
		return results, fmt.Errorf("open authenticated NICo deregistration session: %w", err)
	}
	if deregisterAll {
		ids, err = t.resolveAllCandidates(context.Background(), result, session)
		if err != nil {
			return results, err
		}
	}
	if err := deleteCandidates(context.Background(), result, session, ids); err != nil {
		return results, err
	}
	result.Passed = true
	log.Notice("Deregistered NICo Expected Machines", "count", len(result.RemovedExpectedMachineIDs), "all", deregisterAll)
	return results, nil
}
