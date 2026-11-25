// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_vmaas_vm_image

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/vmaas"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/vmaas/create_vmaas_vm_image/types"
)

const (
	TaskName    = "create-vmaas-vm-image"
	Description = "Imports the golden VM root image through the LaunchLayer vm-images service (VmImage -> CDI DataVolume in the tenant golden namespace) and waits until it is ready; optionally restores a verified pristine OCI disk artifact through the existing PXE HTTP service"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.CreateVmaasVmImage, workflowConf: c}, nil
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
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r))
	source := t.conf.Source
	artifact := vmaas.GoldenArtifactResult{}
	if t.conf.ArtifactSource.Selected() {
		selected := t.conf.ArtifactSource
		if selected.Repository == "" {
			selected.Repository = t.workflowConf.ImageRegistryDefaults().Repository
		}
		artifact, err = vmaas.RestoreGoldenArtifact(client, selected, t.workflowConf.NGC.APIKey)
		if err != nil {
			return r, err
		}
		source = artifact.Source
	}
	result, err := vmaas.CreateVMImage(client, vmaas.VMImageRequest{
		Name: t.conf.Name, Source: source, Capacity: t.conf.Capacity,
		StorageClass: t.conf.StorageClass, VolumeMode: t.conf.VolumeMode, TimeoutMinutes: t.conf.TimeoutMinutes,
		RequireSourceIdentity: t.conf.ArtifactSource.Selected(),
	})
	if err != nil {
		return r, err
	}
	log.Notice(TaskName+": golden image ready", "name", result.Name, "status", result.Status, "created", result.Created)
	r.CreateVmaasVmImage = &types.Result{ArtifactReference: artifact.Reference, ArtifactSHA256: artifact.SHA256, Done: true, Name: result.Name, Status: result.Status, Source: result.Source, Capacity: result.Capacity, Created: result.Created}
	return r, nil
}
