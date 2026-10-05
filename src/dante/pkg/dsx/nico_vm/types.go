// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	vmtypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_vm/types"
)

type InstallRequest struct {
	ImageRegistry      cachetypes.Config
	WorkingDirectory   string
	LocalVMBinaryPath  string
	RemoteVMBinaryPath string
	RemoteVMSourcePath string
	VMBinarySHA256     string
	RuntimeUserID      int
	SudoPassword       string
	UseBundledVMBinary bool
}

type InstallResult struct {
	WorkingDirectory string
	VMBinaryPath     string
	VMBinarySource   string
	VMBinarySHA256   string
	VMVersion        string
	RuntimeUserID    int
	DaemonInstalled  bool
	DoctorOutput     string
	Ready            bool
}

type DeployRequest struct {
	ImageRegistry         cachetypes.Config
	WorkingDirectory      string
	InfraControllerPath   string
	BMCSourceRepository   string
	BMCSourceRevision     string
	KubeconfigPath        string
	KubectlPath           string
	BMC                   BMCSourceConfig
	BMCImage              string
	DPUAgentImage         string
	DHCPServerImage       string
	PXEArtifactImage      string
	PXEBuilderBaseImage   string
	PXEArtifactBaseImage  string
	CoreImage             string
	RuntimeImage          string
	Machines              int
	ForceInject           int
	DPUFactoryBMCPassword string
	SudoPassword          string
	// NestedVirtualization starts ARM64 managed hosts with the virtual EL2
	// exposed (machine virt,virtualization=on) so their guests can run KVM.
	NestedVirtualization bool
}

type DeployResult struct {
	WorkingDirectory string
	VMBinaryPath     string
	StateDirectory   string
	AssetDirectory   string
	AssetSHA256      string
	ToolDirectory    string
	ToolSHA256       string
	StackPath        string
	VMCount          int
	MachineCount     int
	ForceInjected    int
	MultusAttached   bool
	ManagedHosts     []ManagedHostTopology
}

// VerifyRequest checks the VM lab after any required direct Machine discovery
// calls have completed.
type VerifyRequest struct {
	WorkingDirectory string
	KubeconfigPath   string
	KubectlPath      string
	BMCImage         string
	Machines         int
	ForceInject      int
}

// ManagedHostTopology is the deterministic identity presented by one NICo VM
// host, its host BMC, and its paired DPU.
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
	ForceInjected        bool   `yaml:"force_injected" json:"force_injected"`
}

// RearmDPUsRequest recreates selected blank DPU guests for their one-shot PXE flow.
type RearmDPUsRequest struct {
	WorkingDirectory string
	DPUNumbers       []int
	BMCImage         string
	DPUAgentImage    string
	DHCPServerImage  string
}

// RearmHostsRequest prepares selected hosts for PXE after their DPUs enroll.
type RearmHostsRequest struct {
	WorkingDirectory string
	HostNumbers      []int
	BMCImage         string
	DPUAgentImage    string
	DHCPServerImage  string
	// PreservePowerHostNumbers still configures the fabric and PXE override,
	// but leaves these hosts' power cycles to NICo's controller.
	PreservePowerHostNumbers []int
	// SudoPassword lets configure-admin-fabric.sh perform host-side root
	// operations on targets without passwordless sudo.
	SudoPassword string
}

// DPUAgentObservation is one non-blocking observation of a DPU guest.
type DPUAgentObservation struct {
	Number    int    `yaml:"number" json:"number"`
	Name      string `yaml:"name" json:"name"`
	MachineID string `yaml:"machine_id" json:"machine_id"`
	Ready     bool   `yaml:"ready" json:"ready"`
}

// DPUDiscoveryRequest waits for selected DPU guests to obtain their NICo
// Machine interface identities from PXE cloud-init data.
type DPUDiscoveryRequest struct {
	WorkingDirectory string
	DPUNumbers       []int
	TimeoutSeconds   int
}

// DPUDiscoveryObservation is the direct-discovery identity exposed by one DPU
// before its agent has received a Machine certificate.
type DPUDiscoveryObservation struct {
	Number             int    `yaml:"number" json:"number"`
	Name               string `yaml:"name" json:"name"`
	MachineInterfaceID string `yaml:"machine_interface_id" json:"machine_interface_id"`
	Ready              bool   `yaml:"ready" json:"ready"`
}

// HostBootObservation is one non-blocking observation of a host guest.
type HostBootObservation struct {
	Number int    `yaml:"number" json:"number"`
	Name   string `yaml:"name" json:"name"`
	BootID string `yaml:"boot_id" json:"boot_id"`
	Ready  bool   `yaml:"ready" json:"ready"`
}

type DestroyRequest struct {
	WorkingDirectory string
	RemoveVMDir      bool
	KubeconfigPath   string
	KubectlPath      string
	SudoPassword     string
}

type DestroyResult struct {
	WorkingDirectory string
	StackRemoved     bool
	NetworksDetached bool
	MultusRemoved    bool
	DaemonRemoved    bool
	WorkspaceRemoved bool
}

type UninstallRequest struct {
	WorkingDirectory string
	RemoveVMDir      bool
	RuntimeUserID    int
	SudoPassword     string
}

type UninstallResult struct {
	WorkingDirectory string
	DaemonRemoved    bool
	PackagesRemoved  bool
	WorkspaceRemoved bool
}

type BMCSourceConfig = vmtypes.BMCSourceConfig
