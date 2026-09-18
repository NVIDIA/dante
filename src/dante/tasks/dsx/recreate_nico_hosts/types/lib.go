// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package recreate_nico_hosts

// Config controls recreate-nico-hosts. Machine count, force injection,
// nested virtualization, images and sudo password come from the
// deploy-nico-vms configuration so both tasks render the same manifest.
type Config struct {
	Skip             *bool  `yaml:"skip" default:"false" helptext:"If true, skip recreate-nico-hosts"`
	WorkingDirectory string `yaml:"working_directory" path:"true" helptext:"Absolute remote NICo VM working directory; defaults to deploy-nico-vms / install-nico-vm-prereqs results or the deploy-nico-vms setting"`
	HostNumbers      []int  `yaml:"host_numbers" helptext:"Managed-host numbers to recreate (1..machines); empty recreates every host"`
	ExpectDiskGiB    int    `yaml:"expect_disk_gib" default:"0" helptext:"Root disk virtual size (GiB) each recreated blank host must have; 0 means the blank-host image size (128G, blank-host/Image.pkr.hcl), a negative value disables the check"`
	ExpectQEMU       string `yaml:"expect_qemu" helptext:"Optional system emulator every recreated host must run on (for example /opt/qemu/bin/qemu-system-aarch64 after install-vmaas-host-qemu); the running vm daemon must carry the matching VM_QEMU_SYSTEM_AARCH64 override. Defaults to the install-vmaas-host-qemu result when present"`
}

// Result records the recreated hosts and the QEMU each one runs on.
type Result struct {
	Done        bool       `yaml:"done"`
	Hosts       []string   `yaml:"hosts"`
	MachineType string     `yaml:"machine_type"`
	StackPath   string     `yaml:"stack_path"`
	QEMU        []HostQEMU `yaml:"qemu"`
}

// HostQEMU reports the QEMU a recreated host runs on.
type HostQEMU struct {
	Host        string `yaml:"host" json:"host"`
	Executable  string `yaml:"executable" json:"executable"`
	MachineType string `yaml:"machine_type" json:"machine_type"`
}
