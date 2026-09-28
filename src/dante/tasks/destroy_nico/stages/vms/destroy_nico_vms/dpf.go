// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_vms

import (
	_ "embed"
	"fmt"
	"path"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_dpf"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/vms/destroy_nico_vms/types"
)

//go:embed scripts/dpf.sh
var destroyDPFScript string

func (t stage) destroyDPF(sshClient dante_ssh.Client, prior *stages.Results, removedExpectedMachines []string) error {
	working := t.conf.WorkingDirectory
	if working == "" && prior.Deploy.DeployNicoVms != nil {
		working = prior.Deploy.DeployNicoVms.WorkingDirectory
	}
	if working == "" && prior.Deploy.PrepareNicoDpf != nil {
		working = prior.Deploy.PrepareNicoDpf.WorkingDirectory
	}
	if err := nico_dpf.ValidateWorkingDirectory(working); err != nil {
		return err
	}
	// Use current cleanup scripts with the recorded deployment ownership.
	archive, digest, err := nico_dpf.RuntimeArchive()
	if err != nil {
		return fmt.Errorf("package NICo DPF cleanup: %w", err)
	}
	assets := path.Join(working, "dpf/snapshots", digest)
	if _, err := dante_ssh.RunCommandStreamingInput(sshClient, nico_dpf.StageArchiveCommand(assets), archive); err != nil {
		return fmt.Errorf("stage NICo DPF cleanup: %w", err)
	}
	if _, err := dante_ssh.RunScriptStreamingWithEnv(sshClient, destroyDPFScript, map[string]string{
		"DANTE_DPF_WORKING_DIRECTORY": working,
		"DANTE_DPF_ASSET_DIRECTORY":   assets,
	}); err != nil {
		return fmt.Errorf("destroy NICo DPF VMs: %w", err)
	}
	prior.DestroyNicoVms = &types.Result{WorkingDirectory: working, StackRemoved: true, NetworksDetached: true, MultusRemoved: true,
		ExpectedMachinesRemoved: len(removedExpectedMachines), RemovedExpectedMachineIDs: removedExpectedMachines}
	return nil
}
