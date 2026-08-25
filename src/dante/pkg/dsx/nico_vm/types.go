// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

type InstallRequest struct {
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
	WorkingDirectory     string
	InfraControllerPath  string
	KubeconfigPath       string
	KubectlPath          string
	BMCImage             string
	DPUAgentImage        string
	DHCPServerImage      string
	PXEArtifactImage     string
	PXEBuilderBaseImage  string
	PXEArtifactBaseImage string
	CoreImage            string
	RuntimeImage         string
	SudoPassword         string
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
	MultusAttached   bool
	ManagedHosts     []ManagedHostTopology
}

// ManagedHostTopology is the deterministic identity presented by one NICo VM
// host, its host BMC, and its paired DPU.
type ManagedHostTopology struct {
	Number        int    `yaml:"number" json:"number"`
	HostName      string `yaml:"host_name" json:"host_name"`
	DPUName       string `yaml:"dpu_name" json:"dpu_name"`
	HostBMCName   string `yaml:"host_bmc_name" json:"host_bmc_name"`
	BMCMACAddress string `yaml:"bmc_mac_address" json:"bmc_mac_address"`
	ChassisSerial string `yaml:"chassis_serial" json:"chassis_serial"`
	DPUSerial     string `yaml:"dpu_serial" json:"dpu_serial"`
}

// RearmDPUsRequest recreates selected blank DPU guests for their one-shot PXE flow.
type RearmDPUsRequest struct {
	WorkingDirectory string
	DPUNumbers       []int
	BMCImage         string
	DPUAgentImage    string
}

// DPUAgentObservation is one non-blocking observation of a DPU guest.
type DPUAgentObservation struct {
	Number    int    `yaml:"number" json:"number"`
	Name      string `yaml:"name" json:"name"`
	MachineID string `yaml:"machine_id" json:"machine_id"`
	Ready     bool   `yaml:"ready" json:"ready"`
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
