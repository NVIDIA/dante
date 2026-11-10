// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

import (
	"fmt"
	"strings"

	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/deploy_nico_vms/types"
)

// configField is one deploy-nico-vms setting and whether the configuration
// sets it.
type configField struct {
	name string
	set  bool
}

// removedLabFields configured the non-DPF lab attached to NICo, which ran the
// NVUE DPU shim. Neither the DPF lab nor hardware_only reads them.
func removedLabFields(conf types.Config) []configField {
	return []configField{
		{"dpu_agent_image", strings.TrimSpace(conf.DPUAgentImage) != ""},
		{"dhcp_server_image", strings.TrimSpace(conf.DHCPServerImage) != ""},
		{"pxe_artifact_image", strings.TrimSpace(conf.PXEArtifactImage) != ""},
		{"pxe_builder_base_image", strings.TrimSpace(conf.PXEBuilderBaseImage) != ""},
		{"core_image", strings.TrimSpace(conf.CoreImage) != ""},
		{"runtime_image", strings.TrimSpace(conf.RuntimeImage) != ""},
		{"dpu_factory_bmc_password", conf.DPUFactoryBMCPassword != ""},
	}
}

// hardwareOnlyFields are read only by hardware_only; the DPF lab ignores them.
// hardware_only uses sudo_password for its host bridge operations.
func hardwareOnlyFields(conf types.Config) []configField {
	return []configField{
		{"bmc", conf.BMC != (vmtypes.BMCSourceConfig{})},
		{"bmc_image", strings.TrimSpace(conf.BMCImage) != ""},
		{"force_inject", conf.ForceInject != 0},
		{"nested_virtualization", conf.NestedVirtualization != nil && *conf.NestedVirtualization},
		{"sudo_password", conf.SudoPassword != ""},
	}
}

// IgnoredFields returns the settings that the selected mode does not read but
// that DANTE accepts, so that workspaces generated before the non-DPF lab was
// removed keep working. The DPF template still sets the paths and the BMC
// source pins, and a cached deploy sets pxe_artifact_base_image. The caller
// reports them as warnings.
func IgnoredFields(conf types.Config) []string {
	fields := []configField{
		{"infra_controller_path", strings.TrimSpace(conf.InfraControllerPath) != ""},
		{"kubeconfig_path", strings.TrimSpace(conf.KubeconfigPath) != ""},
		{"kubectl_path", strings.TrimSpace(conf.KubectlPath) != ""},
		{"pxe_artifact_base_image", strings.TrimSpace(conf.PXEArtifactBaseImage) != ""},
	}
	if !enabled(conf.HardwareOnly) {
		fields = append(fields,
			configField{"bmc_source_repository", strings.TrimSpace(conf.BMCSourceRepository) != ""},
			configField{"bmc_source_revision", strings.TrimSpace(conf.BMCSourceRevision) != ""},
		)
	}
	return setFieldNames(fields)
}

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
		if names := setFieldNames(removedLabFields(conf)); len(names) > 0 {
			return fmt.Errorf("deploy-nico-vms hardware_only does not use %s, which configured the removed non-DPF lab; remove them", strings.Join(names, ", "))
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
	if names := setFieldNames(append(removedLabFields(conf), hardwareOnlyFields(conf)...)); len(names) > 0 {
		return fmt.Errorf("deploy-nico-vms with dpf.enabled: true does not use %s; remove them", strings.Join(names, ", "))
	}
	return nil
}

func setFieldNames(fields []configField) []string {
	var names []string
	for _, field := range fields {
		if field.set {
			names = append(names, field.name)
		}
	}
	return names
}

func enabled(value *bool) bool {
	return value != nil && *value
}
