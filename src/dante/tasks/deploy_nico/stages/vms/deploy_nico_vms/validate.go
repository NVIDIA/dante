// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	"fmt"

	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms/types"
)

// ValidateConfig rejects deploy-nico-vms settings that the selected mode
// cannot use. deploy-nico calls it from InitTask, before any deployment work,
// and the stage repeats it for callers that bypass task initialization.
func ValidateConfig(conf types.Config) error {
	if enabled(conf.Skip) {
		return nil
	}
	if enabled(conf.HardwareOnly) {
		if conf.Machines < 0 || conf.Machines > 99 {
			return fmt.Errorf("deploy-nico-vms machines must be between 1 and 99")
		}
		if enabled(conf.DPF.Enabled) {
			return fmt.Errorf("deploy-nico-vms hardware_only requires dpf.enabled: false")
		}
		if conf.ForceInject != 0 {
			return fmt.Errorf("deploy-nico-vms hardware_only requires force_inject: 0; an external controller provisions every DPU")
		}
		if conf.Bundle.Reference != "" {
			return fmt.Errorf("deploy-nico-vms hardware_only requires no bundle.reference; it builds its own hardware images")
		}
		return nil
	}
	if enabled(conf.ExportNetworks) {
		return fmt.Errorf("deploy-nico-vms hardware_export_networks requires hardware_only: true")
	}
	if !enabled(conf.DPF.Enabled) {
		return fmt.Errorf("deploy-nico-vms requires dpf.enabled: true or hardware_only: true; the non-DPF modeled DPUs attached to NICo ran the NVUE DPU shim, which DANTE no longer ships. Set vm_lifecycle: false to deploy only the control plane")
	}
	if conf.Machines != 0 && conf.Machines != 3 {
		return fmt.Errorf("DPF modeled hardware requires machines: 3")
	}
	return nil
}

func enabled(value *bool) bool {
	return value != nil && *value
}
