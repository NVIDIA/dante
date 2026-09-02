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
