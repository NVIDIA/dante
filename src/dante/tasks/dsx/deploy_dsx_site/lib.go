// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_dsx_site

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/dsx_os_sim"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_dsx_site/types"
)

const (
	TaskName    = "deploy-dsx-site"
	Description = "Brings up a dsx-site simulator (VM topology, BMCs, DPF DPUs, InfraSim racks) on the SSH target host"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.DeployDsxSite, workflowConf: c}, nil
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
	client := dsx_os_sim.NewClient(sshClient, t.conf.Site)
	digest, err := client.Stage()
	if err != nil {
		return r, fmt.Errorf("%s: %w", TaskName, err)
	}
	if err := client.EnsureHostContainer(digest); err != nil {
		return r, fmt.Errorf("%s: %w", TaskName, err)
	}
	stages := t.conf.Stages
	if len(stages) == 0 {
		stages = []string{"all"}
	}
	r.DeployDsxSite = &types.Result{AssetsSHA256: digest, Stages: stages}
	if t.conf.ContainerEnabled() && t.conf.CSCHostImageOrDefault() == "nvke" && needsNVKE(stages) {
		// NVKE's package build needs podman 4 and GNU awk, which the Ubuntu 22.04 host container lacks: the NVKE
		// catalog artifacts are got on the host, in the catalog the container shares (work_dir).
		log.Info("getting the NVKE catalog artifacts on the host", "assets_sha256", digest)
		if _, err := client.RunOnHost(digest, "nvke-host-catalog.sh", nil); err != nil {
			return r, fmt.Errorf("%s: NVKE catalog artifacts on the host: %w", TaskName, err)
		}
	}
	log.Info("deploying dsx-site", "stages", stages, "assets_sha256", digest, "host_container", t.conf.ContainerEnabled())
	if _, err := client.Run(digest, "dsx-site.sh", nil, stages...); err != nil {
		return r, fmt.Errorf("%s stages %v: %w", TaskName, stages, err)
	}
	log.Info("dsx-site deployed", "stages", stages, "assets_sha256", digest)
	return r, nil
}

// needsNVKE reports whether the stages include one that uses the NVKE catalog artifacts.
func needsNVKE(stages []string) bool {
	for _, stage := range stages {
		switch stage {
		case "all", "dante_topology_images", "nvke_artifacts":
			return true
		}
	}
	return false
}
