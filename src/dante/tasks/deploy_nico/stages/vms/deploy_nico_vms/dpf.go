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
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms/types"
)

//go:embed scripts/dpf.sh
var deployDPFScript string

func (t stage) deployDPF(prior *stages.Results, workingDirectory string) error {
	if err := nico_vm.ValidateVMBundle(t.conf.Bundle, false); err != nil {
		return err
	}
	if t.conf.DPF.DiscoveryRetrySeconds != 0 && t.conf.DPF.DiscoveryRetrySeconds < 300 {
		return fmt.Errorf("dpf.discovery_retry_seconds must be zero or at least 300")
	}
	if t.conf.DPF.HostMemoryMiB != 0 && t.conf.DPF.HostMemoryMiB < 4096 {
		return fmt.Errorf("dpf.host_memory_mib must be zero or at least 4096")
	}
	if err := nico_vm.ValidateWorkingDirectory(workingDirectory); err != nil {
		return err
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	archive, digest, err := nico_vm.DPFArchive()
	if err != nil {
		return fmt.Errorf("package NICo DPF validation: %w", err)
	}
	assets := path.Join(workingDirectory, "dpf/snapshots", digest)
	if _, err := dante_ssh.RunCommandStreamingInput(sshClient, nico_vm.StageArchiveCommand(assets), archive); err != nil {
		return fmt.Errorf("stage NICo DPF validation: %w", err)
	}
	if err := nico_vm.NewClient(sshClient).VerifyVMBundleSelection(t.conf.Bundle, workingDirectory, assets); err != nil {
		return err
	}
	if _, err := dante_ssh.RunScriptStreamingWithEnv(sshClient, deployDPFScript, map[string]string{
		"DANTE_DPF_WORKING_DIRECTORY":       workingDirectory,
		"DANTE_DPF_ASSET_DIRECTORY":         assets,
		"DANTE_DPF_CONTROL_PLANE_ONLY":      strconv.FormatBool(t.conf.DPF.ControlPlaneOnly != nil && *t.conf.DPF.ControlPlaneOnly),
		"DANTE_DPF_DISCOVERY_RETRY_SECONDS": strconv.Itoa(t.conf.DPF.DiscoveryRetrySeconds),
		"DANTE_DPF_HOST_MEMORY_MIB":         strconv.Itoa(t.conf.DPF.HostMemoryMiB),
	}); err != nil {
		return fmt.Errorf("deploy NICo DPF VMs: %w", err)
	}
	if t.conf.DPF.ControlPlaneOnly != nil && *t.conf.DPF.ControlPlaneOnly {
		prior.DeployNicoVms = &types.Result{DPFEnabled: true, ControlPlaneOnly: true, WorkingDirectory: workingDirectory}
		return nil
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
		AssetDirectory: path.Join(workingDirectory, "dpf/runtime/source"), StackPath: path.Join(workingDirectory, "dpf/runtime/launch-vm.yaml"),
		VMCount: 13, MachineCount: 3, MultusAttached: true, ManagedHosts: managedHostResults(hosts)}
	if prior.PrepareNicoDpf != nil {
		result.AssetSHA256 = prior.PrepareNicoDpf.AssetSHA256
	}
	prior.DeployNicoVms = result
	return nil
}
