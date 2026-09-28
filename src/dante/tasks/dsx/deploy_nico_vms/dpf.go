// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	_ "embed"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_dpf"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_nico_vms/types"
)

//go:embed scripts/dpf.sh
var deployDPFScript string

func (t Task) deployDPF(r tasks.WorkflowResults, workingDirectory string) (tasks.WorkflowResults, error) {
	if err := nico_dpf.ValidateWorkingDirectory(workingDirectory); err != nil {
		return r, err
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	archive, digest, err := nico_dpf.RuntimeArchive()
	if err != nil {
		return r, fmt.Errorf("package NICo DPF validation: %w", err)
	}
	assets := path.Join(workingDirectory, "dpf/snapshots", digest)
	if _, err := dante_ssh.RunCommandStreamingInput(sshClient, nico_dpf.StageArchiveCommand(assets), archive); err != nil {
		return r, fmt.Errorf("stage NICo DPF validation: %w", err)
	}
	if _, err := dante_ssh.RunScriptStreamingWithEnv(sshClient, deployDPFScript, map[string]string{
		"DANTE_DPF_WORKING_DIRECTORY":  workingDirectory,
		"DANTE_DPF_ASSET_DIRECTORY":    assets,
		"DANTE_DPF_CONTROL_PLANE_ONLY": strconv.FormatBool(t.conf.DPF.ControlPlaneOnly != nil && *t.conf.DPF.ControlPlaneOnly),
	}); err != nil {
		return r, fmt.Errorf("deploy NICo DPF VMs: %w", err)
	}
	if t.conf.DPF.ControlPlaneOnly != nil && *t.conf.DPF.ControlPlaneOnly {
		r.DeployNicoVms = &types.Result{DPFEnabled: true, ControlPlaneOnly: true, WorkingDirectory: workingDirectory}
		return r, nil
	}
	hosts := nico_vm.DefaultManagedHostTopology()
	for index := range hosts {
		host := &hosts[index]
		host.HostName = strings.Replace(host.HostName, "nico-local-", "nico-local-dpf-", 1)
		host.DPUName = strings.Replace(host.DPUName, "nico-local-", "nico-local-dpf-", 1)
		host.HostBMCName = strings.Replace(host.HostBMCName, "nico-local-", "nico-local-dpf-", 1)
	}
	result := &types.Result{DPFEnabled: true, WorkingDirectory: workingDirectory,
		VMBinaryPath: path.Join(workingDirectory, "bin/vm"), StateDirectory: path.Join(workingDirectory, "state"),
		AssetDirectory: path.Join(workingDirectory, "dpf/runtime/source"), StackPath: path.Join(workingDirectory, "dpf/runtime/source/examples/nico-local-dpf/vm.yaml"),
		VMCount: 13, MachineCount: 3, MultusAttached: true, ManagedHosts: managedHostResults(hosts)}
	if r.PrepareNicoDpf != nil {
		result.AssetSHA256 = r.PrepareNicoDpf.AssetSHA256
	}
	r.DeployNicoVms = result
	return r, nil
}
