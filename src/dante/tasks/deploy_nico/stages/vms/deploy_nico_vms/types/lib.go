// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_vms

type Config struct {
	Skip             *bool     `yaml:"skip" default:"false" helptext:"Skip DPF VM deployment"`
	WorkingDirectory string    `yaml:"working_directory" path:"true" helptext:"Prepared DPF VM working directory"`
	DPF              DPFConfig `yaml:"dpf" helptext:"DPF VM deployment settings"`
}

type DPFConfig struct {
	DiscoveryRetrySeconds       int   `yaml:"discovery_retry_seconds" default:"0" helptext:"NICo lab controller reboot retry interval; zero preserves the existing setting, otherwise at least 300 seconds"`
	PowerDownWaitSeconds        int   `yaml:"power_down_wait_seconds" default:"0" helptext:"NICo lab controller wait between host power-off and power-on; zero preserves the existing setting"`
	StateIterationSeconds       int   `yaml:"state_iteration_seconds" default:"0" helptext:"NICo lab machine state controller periodic iteration interval; zero preserves the existing setting"`
	SiteExplorerIntervalSeconds int   `yaml:"site_explorer_interval_seconds" default:"0" helptext:"NICo lab Site Explorer run interval; zero preserves the existing setting"`
	PreingestionIntervalSeconds int   `yaml:"preingestion_interval_seconds" default:"0" helptext:"NICo lab preingestion run interval; zero preserves the existing setting"`
	MachineValidation           *bool `yaml:"machine_validation" default:"true" helptext:"Keep NICo machine validation as deployed; false turns it off, so a host becomes Ready without its validation and post-validation restarts"`
	HostMemoryMiB               int   `yaml:"host_memory_mib" default:"0" helptext:"Managed host RAM in MiB; zero preserves the prepared stack, otherwise at least 4096; DPU memory is unchanged"`
	ControlPlaneOnly            *bool `yaml:"control_plane_only" default:"false" helptext:"Reconcile only the DPU-facing API endpoint and server certificate of an activated DPF deployment; do not operate on VMs or retry provisioning"`
	WidenMetalLBASN             *bool `yaml:"widen_metallb_asn" default:"false" helptext:"Declare the installed MetalLB BGPPeer ASN fields as int64 before creating the lab peer; needed when Kubernetes 1.35 or later rejects the int32 bounds of MetalLB 0.15 and earlier"`
}

type Result struct {
	ControlPlaneOnly bool                  `yaml:"control_plane_only,omitempty"`
	DPFEnabled       bool                  `yaml:"dpf_enabled"`
	WorkingDirectory string                `yaml:"working_directory"`
	VMBinaryPath     string                `yaml:"vm_binary_path"`
	StateDirectory   string                `yaml:"state_directory"`
	AssetDirectory   string                `yaml:"asset_directory"`
	AssetSHA256      string                `yaml:"asset_sha256"`
	ToolDirectory    string                `yaml:"tool_directory"`
	ToolSHA256       string                `yaml:"tool_sha256"`
	StackPath        string                `yaml:"stack_path"`
	VMCount          int                   `yaml:"vm_count"`
	MachineCount     int                   `yaml:"machine_count"`
	MultusAttached   bool                  `yaml:"multus_attached"`
	ManagedHosts     []ManagedHostTopology `yaml:"managed_hosts"`
}

// ManagedHostTopology is the task-facing, dependency-free VM identity record.
type ManagedHostTopology struct {
	Number               int    `yaml:"number" json:"number"`
	HostName             string `yaml:"host_name" json:"host_name"`
	DPUName              string `yaml:"dpu_name" json:"dpu_name"`
	HostBMCName          string `yaml:"host_bmc_name" json:"host_bmc_name"`
	BMCMACAddress        string `yaml:"bmc_mac_address" json:"bmc_mac_address"`
	DPUBMCMACAddress     string `yaml:"dpu_bmc_mac_address" json:"dpu_bmc_mac_address"`
	DPUFactoryMACAddress string `yaml:"dpu_factory_mac_address" json:"dpu_factory_mac_address"`
	ChassisSerial        string `yaml:"chassis_serial" json:"chassis_serial"`
	DPUSerial            string `yaml:"dpu_serial" json:"dpu_serial"`
}
