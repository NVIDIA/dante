// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package uninstall_nico_vm_prereqs

type Config struct {
	Skip             *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo VM prerequisite removal"`
	WorkingDirectory string `yaml:"working_directory" path:"true" helptext:"Absolute remote NICo VM working directory managed by this task"`
	RemoveVMDir      *bool  `yaml:"remove_vm_dir" default:"false" helptext:"If true, remove the NICo VM working directory and its cached images after prerequisite cleanup"`
	RuntimeUserID    int    `yaml:"runtime_user_id" default:"0" helptext:"UID whose DANTE AppArmor, udev, KVM, and vhost-vsock configuration is removed; zero selects the SSH user UID"`
	SudoPassword     string `yaml:"sudo_password" envalias:"NICO_VM_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password for apt and host-policy cleanup; defaults to ssh.password"`
}

type Result struct {
	WorkingDirectory string `yaml:"working_directory"`
	DaemonRemoved    bool   `yaml:"daemon_removed"`
	PackagesRemoved  bool   `yaml:"packages_removed"`
	WorkspaceRemoved bool   `yaml:"workspace_removed"`
}
