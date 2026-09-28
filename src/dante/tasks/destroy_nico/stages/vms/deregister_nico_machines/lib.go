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
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/deregister_nico_machines/types"
)

const (
	stageName = "deregister-nico-machines"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the deregister-nico-machines stage: Deletes selected or
// explicitly all Expected Machines from one NICo Site without changing VMs,
// Multus, or the NICo control plane. It records its result on
// prior.DeregisterNicoMachines so later stages can consume it, and also
// returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DeregisterNicoMachines, err
}

func (t stage) run(results *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	deregisterAll := t.conf.DeregisterAll != nil && *t.conf.DeregisterAll
	result := &types.Result{DeregisterAll: deregisterAll}
	results.DeregisterNicoMachines = result
	ids := configuredExpectedMachineIDs(t.conf, results)
	if !deregisterAll && len(ids) == 0 {
		result.Passed = true
		log.Notice("No NICo Expected Machines selected for deregistration")
		return nil
	}
	sourcePath := strings.TrimSpace(t.conf.SourcePath)
	if sourcePath == "" && results.Deploy.ConfigureNico != nil {
		sourcePath = strings.TrimSpace(results.Deploy.ConfigureNico.SourcePath)
	}
	if sourcePath == "" && results.Deploy.CheckoutNicoSource != nil {
		sourcePath = strings.TrimSpace(results.Deploy.CheckoutNicoSource.SourcePath)
	}
	if sourcePath == "" {
		return fmt.Errorf("%s requires source_path or a configure-nico/checkout-nico-source result", stageName)
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	remoteNICo := nico.NewRemoteClient(sshClient, "")
	closeForwards, err := t.ensureEndpointForwards(sshClient, remoteNICo)
	if err != nil {
		return err
	}
	defer closeForwards()
	contract, err := remoteNICo.LoadOpenAPIContract(sourcePath)
	if err != nil {
		return fmt.Errorf("load deployed NICo OpenAPI contract: %w", err)
	}
	request, err := t.machineFlowRequest(contract)
	if err != nil {
		return err
	}
	httpClient := nico.NewLifecycleHTTPClient(nil, t.conf.APIInsecureSkipVerify != nil && *t.conf.APIInsecureSkipVerify)
	session, operations, err := httpClient.OpenMachineFlow(context.Background(), request)
	for _, operation := range operations {
		appendOperation(result, operation)
	}
	if err != nil {
		return fmt.Errorf("open authenticated NICo deregistration session: %w", err)
	}
	if deregisterAll {
		ids, err = t.resolveAllCandidates(context.Background(), result, session)
		if err != nil {
			return err
		}
	}
	if err := deleteCandidates(context.Background(), result, session, ids); err != nil {
		return err
	}
	result.Passed = true
	log.Notice("Deregistered NICo Expected Machines", "count", len(result.RemovedExpectedMachineIDs), "all", deregisterAll)
	return nil
}
