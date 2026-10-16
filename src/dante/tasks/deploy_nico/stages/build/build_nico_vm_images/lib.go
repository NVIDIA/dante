// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_nico_vm_images

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/build/build_nico_vm_images/types"
)

// Run builds artifacts on the configured host and records only this stage's result.
func Run(w tasks.WorkflowConfig, c types.Config, prior *stages.Results) (*types.Result, error) {
	if c.Enabled == nil || !*c.Enabled {
		return prior.BuildNicoVmImages, nil
	}
	client := nico_vm.NewLocalClient()
	if c.Local != nil && !*c.Local {
		ssh, closeSSH, err := connection.Connect(w.SSH, w.Global.WorkspaceDir, "build-nico-vm-images")
		if err != nil {
			return prior.BuildNicoVmImages, err
		}
		defer closeSSH()
		client = nico_vm.NewClient(ssh)
	}
	result, err := client.BuildVMImages(c.Config)
	prior.BuildNicoVmImages = &result
	return prior.BuildNicoVmImages, err
}
