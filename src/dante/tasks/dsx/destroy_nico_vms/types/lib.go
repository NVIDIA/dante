// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_vms

type Config struct {
	Skip             *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo managed-host VM destruction"`
	WorkingDirectory string `yaml:"working_directory" path:"true" helptext:"Absolute remote NICo VM working directory containing the workspace-local vm binary and state"`
	RemoveVMDir      *bool  `yaml:"remove_vm_dir" default:"false" helptext:"If true, remove the NICo VM working directory and its cached images after teardown"`
	KubeconfigPath   string `yaml:"kubeconfig_path" path:"true" helptext:"Remote kubeconfig used to remove NICo Multus attachments before VM teardown"`
	KubectlPath      string `yaml:"kubectl_path" path:"true" default:"/snap/microk8s/current/kubectl" helptext:"Remote kubectl executable used for NICo attachment cleanup"`
	SudoPassword     string `yaml:"sudo_password" envalias:"NICO_VM_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password for Multus and host bridge cleanup; defaults to ssh.password"`
}

type Result struct {
	WorkingDirectory string `yaml:"working_directory"`
	StackRemoved     bool   `yaml:"stack_removed"`
	NetworksDetached bool   `yaml:"networks_detached"`
	MultusRemoved    bool   `yaml:"multus_removed"`
	DaemonRemoved    bool   `yaml:"daemon_removed"`
	WorkspaceRemoved bool   `yaml:"workspace_removed"`
}
