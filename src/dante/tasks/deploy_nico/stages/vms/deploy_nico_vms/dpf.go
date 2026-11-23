// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	_ "embed"
	"fmt"
	"path"
	"strconv"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms/types"
)

//go:embed scripts/dpf.sh
var deployDPFScript string

func (t stage) deployDPF(prior *stages.Results, workingDirectory string) error {
	if t.conf.DPF.DiscoveryRetrySeconds != 0 && t.conf.DPF.DiscoveryRetrySeconds < 300 {
		return fmt.Errorf("dpf.discovery_retry_seconds must be zero or at least 300")
	}
	if t.conf.DPF.PowerDownWaitSeconds < 0 || t.conf.DPF.StateIterationSeconds < 0 {
		return fmt.Errorf("dpf.power_down_wait_seconds and dpf.state_iteration_seconds must not be negative")
	}
	if t.conf.DPF.SiteExplorerIntervalSeconds < 0 || t.conf.DPF.PreingestionIntervalSeconds < 0 {
		return fmt.Errorf("dpf.site_explorer_interval_seconds and dpf.preingestion_interval_seconds must not be negative")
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
	if _, err := dante_ssh.RunScriptStreamingWithEnv(sshClient, deployDPFScript, map[string]string{
		"DANTE_DPF_WORKING_DIRECTORY":              workingDirectory,
		"DANTE_DPF_ASSET_DIRECTORY":                assets,
		"DANTE_DPF_CONTROL_PLANE_ONLY":             strconv.FormatBool(t.conf.DPF.ControlPlaneOnly != nil && *t.conf.DPF.ControlPlaneOnly),
		"DANTE_DPF_DISCOVERY_RETRY_SECONDS":        strconv.Itoa(t.conf.DPF.DiscoveryRetrySeconds),
		"DANTE_DPF_POWER_DOWN_WAIT_SECONDS":        strconv.Itoa(t.conf.DPF.PowerDownWaitSeconds),
		"DANTE_DPF_STATE_ITERATION_SECONDS":        strconv.Itoa(t.conf.DPF.StateIterationSeconds),
		"DANTE_DPF_SITE_EXPLORER_INTERVAL_SECONDS": strconv.Itoa(t.conf.DPF.SiteExplorerIntervalSeconds),
		"DANTE_DPF_PREINGESTION_INTERVAL_SECONDS":  strconv.Itoa(t.conf.DPF.PreingestionIntervalSeconds),
		"DANTE_DPF_MACHINE_VALIDATION":             strconv.FormatBool(t.conf.DPF.MachineValidation == nil || *t.conf.DPF.MachineValidation),
		"DANTE_DPF_HOST_MEMORY_MIB":                strconv.Itoa(t.conf.DPF.HostMemoryMiB),
		"DANTE_DPF_WIDEN_METALLB_ASN":              strconv.FormatBool(t.conf.DPF.WidenMetalLBASN != nil && *t.conf.DPF.WidenMetalLBASN),
	}); err != nil {
		return fmt.Errorf("deploy NICo DPF VMs: %w", err)
	}
	if t.conf.DPF.ControlPlaneOnly != nil && *t.conf.DPF.ControlPlaneOnly {
		prior.DeployNicoVms = &types.Result{DPFEnabled: true, ControlPlaneOnly: true, WorkingDirectory: workingDirectory}
		return nil
	}
	hosts := nico_vm.DefaultManagedHostTopology()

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
