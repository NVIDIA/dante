// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_mock_aifactory_data

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_mock_aifactory_data/types"
)

const (
	TaskName    = "destroy-mock-aifactory-data"
	Description = "Removes the deterministic AI factory fixtures from NICo-owned PostgreSQL databases"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DestroyMockAifactoryData, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()

	result, err := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).DestroyMockAIFactoryData(nico.MockAIFactoryRequest{
		Confirm:                   t.conf.Confirm != nil && *t.conf.Confirm,
		RequireAllDatabases:       t.conf.RequireAllDatabases != nil && *t.conf.RequireAllDatabases,
		Scenario:                  t.conf.Scenario,
		Organization:              t.conf.Organization,
		Seed:                      t.conf.Seed,
		Sites:                     t.conf.Sites,
		Tenants:                   t.conf.Tenants,
		RacksPerSite:              t.conf.RacksPerSite,
		ComputeTraysPerRack:       t.conf.ComputeTraysPerRack,
		SwitchesPerRack:           t.conf.SwitchesPerRack,
		PowerShelvesPerRack:       t.conf.PowerShelvesPerRack,
		VPCsPerTenantPerSite:      t.conf.VPCsPerTenantPerSite,
		SubnetsPerVPC:             t.conf.SubnetsPerVPC,
		MachineUtilizationPercent: t.conf.MachineUtilizationPercent,
		HistoricalTasks:           t.conf.HistoricalTasks,
	})
	if err != nil {
		return r, fmt.Errorf("destroy mock AI factory data: %w", err)
	}

	dbResults := make([]types.DatabaseResult, 0, len(result.Databases))
	for _, database := range result.Databases {
		dbResults = append(dbResults, types.DatabaseResult{
			Name: database.Name, Status: database.Status, Rows: database.Rows, Message: database.Message,
		})
		log.Notice("NICo mock database cleanup", "database", database.Name, "status", database.Status, "rows", database.Rows)
	}
	r.DestroyMockAifactoryData = &types.Result{Scenario: result.Scenario, Organization: result.Organization, Seed: result.Seed, Databases: dbResults}
	return r, nil
}
