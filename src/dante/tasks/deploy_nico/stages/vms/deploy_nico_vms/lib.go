// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms/types"
)

const (
	stageName = "deploy-nico-vms"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the deploy-nico-vms stage: Deploys the prepared three-host DPF
// managed-host VM lab, or with hardware_only only the emulated hardware for an
// external controller. It records its result on prior.DeployNicoVms so later
// stages can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DeployNicoVms, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	workingDirectory := t.conf.WorkingDirectory
	if workingDirectory == "" && prior.PrepareNicoDpf != nil {
		workingDirectory = prior.PrepareNicoDpf.WorkingDirectory
	}
	if workingDirectory == "" && prior.InstallNicoVmPrereqs != nil {
		workingDirectory = prior.InstallNicoVmPrereqs.WorkingDirectory
	}
	if t.conf.HardwareOnly != nil && *t.conf.HardwareOnly {
		machines := t.conf.Machines
		if machines == 0 {
			machines = 3
		}
		if machines < 1 || machines > 99 {
			return fmt.Errorf("deploy-nico-vms machines must be between 1 and 99")
		}
		if t.conf.DPF.Enabled != nil && *t.conf.DPF.Enabled {
			return fmt.Errorf("deploy-nico-vms hardware_only requires dpf.enabled: false")
		}
		if t.conf.ForceInject != 0 {
			return fmt.Errorf("deploy-nico-vms hardware_only requires force_inject: 0; an external controller provisions every DPU")
		}
		if t.conf.Bundle.Reference != "" {
			return fmt.Errorf("deploy-nico-vms hardware_only requires no bundle.reference; it builds its own hardware images")
		}
		if prior.PrepareNicoDpf != nil {
			return fmt.Errorf("deploy-nico-vms hardware_only requires no prepare-nico-dpf results; it does not use DPF")
		}
		return t.deployHardware(prior, workingDirectory, machines)
	}
	if t.conf.ExportNetworks != nil && *t.conf.ExportNetworks {
		return fmt.Errorf("deploy-nico-vms hardware_export_networks requires hardware_only: true")
	}
	if t.conf.DPF.Enabled == nil || !*t.conf.DPF.Enabled {
		return fmt.Errorf("deploy-nico-vms requires dpf.enabled: true or hardware_only: true; the non-DPF modeled DPUs attached to NICo ran the NVUE DPU shim, which DANTE no longer ships")
	}
	if t.conf.Machines != 0 && t.conf.Machines != 3 {
		return fmt.Errorf("DPF modeled hardware requires machines: 3")
	}
	return t.deployDPF(prior, workingDirectory)
}

// sudoPassword is the configured sudo_password, or the SSH password when it
// is empty, for host network operations.
func (t stage) sudoPassword() string {
	if t.conf.SudoPassword != "" {
		return t.conf.SudoPassword
	}
	return t.workflowConf.SSH.Password
}

// deployHardware starts the hardware-only lab: no NICo control plane, so no
// direct DPU discovery and no NICo readiness verification follow.
func (t stage) deployHardware(prior *stages.Results, workingDirectory string, machines int) error {
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	result, err := nico_vm.NewClient(sshClient).DeployHardware(nico_vm.HardwareDeployRequest{
		ImageRegistry: t.conf.ImageRegistry, WorkingDirectory: workingDirectory,
		BMC: t.conf.BMC, BMCImage: t.conf.BMCImage,
		BMCSourceRepository: t.conf.BMCSourceRepository, BMCSourceRevision: t.conf.BMCSourceRevision,
		Machines:             machines,
		SudoPassword:         t.sudoPassword(),
		ExportNetworks:       t.conf.ExportNetworks != nil && *t.conf.ExportNetworks,
		NestedVirtualization: t.conf.NestedVirtualization != nil && *t.conf.NestedVirtualization,
	})
	if err != nil {
		return err
	}
	prior.DeployNicoVms = &types.Result{
		WorkingDirectory: result.WorkingDirectory, VMBinaryPath: result.VMBinaryPath,
		StateDirectory: result.StateDirectory, AssetDirectory: result.AssetDirectory,
		AssetSHA256: result.AssetSHA256, ToolDirectory: result.ToolDirectory,
		ToolSHA256: result.ToolSHA256, StackPath: result.StackPath,
		VMCount: result.VMCount, MachineCount: result.MachineCount,
		HardwareOnly: true,
		ManagedHosts: managedHostResults(result.ManagedHosts),
	}
	return nil
}

func managedHostResults(hosts []nico_vm.ManagedHostTopology) []types.ManagedHostTopology {
	results := make([]types.ManagedHostTopology, 0, len(hosts))
	for _, host := range hosts {
		results = append(results, types.ManagedHostTopology{
			Number: host.Number, HostName: host.HostName, DPUName: host.DPUName,
			HostBMCName: host.HostBMCName, BMCMACAddress: host.BMCMACAddress,
			DPUBMCMACAddress:     host.DPUBMCMACAddress,
			DPUFactoryMACAddress: host.DPUFactoryMACAddress,
			ChassisSerial:        host.ChassisSerial, DPUSerial: host.DPUSerial,
			ForceInjected: host.ForceInjected,
		})
	}
	return results
}
