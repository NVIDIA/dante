// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package build_nico_simulator_images

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_lab"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/build_nico_simulator_images/types"
)

const TaskName = "build-nico-simulator-images"
const Description = "Clones pinned Stratum and RMS sources, builds native images and publishes them to the configured registry"

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.BuildNicoSimulatorImages, workflowConf: c}, nil
}
func (t Task) GetName() string { return TaskName }
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	c := t.conf
	if c.Skip != nil && *c.Skip {
		return r, nil
	}
	ssh, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	result, err := nico_lab.NewClient(ssh).BuildSimulatorImages(nico_lab.SimulatorBuildRequest{BuildFleetNetwork: c.BuildFleetNetwork != nil && *c.BuildFleetNetwork, StratumPatchPath: c.StratumPatchPath, StratumPatchSHA256: c.StratumPatchSHA256, SourceRoot: c.SourceRoot, StratumRepository: c.StratumRepository, StratumRevision: c.StratumRevision, RMSRepository: c.RMSRepository, RMSRevision: c.RMSRevision, Registry: c.Registry, BazelPath: c.BazelPath, BazelCachePath: c.BazelCachePath, Jobs: c.Jobs, TimeoutSeconds: c.TimeoutSeconds})
	if err != nil {
		return r, err
	}
	v := types.Result(result)
	r.BuildNicoSimulatorImages = &v
	return r, nil
}
