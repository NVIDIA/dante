// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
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

// Run executes the deploy-nico-vms stage: Creates a scalable NICo managed-host
// VM lab, directly registers a configurable leading population, and reserves
// the remaining population for full lifecycle onboarding. It records its
// result on prior.DeployNicoVms so later stages can consume it, and also
// returns it.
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
	return t.deployDPF(prior, workingDirectory)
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
		})
	}
	return results
}
