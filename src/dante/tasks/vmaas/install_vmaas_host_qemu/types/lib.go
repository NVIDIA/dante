// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_vmaas_host_qemu

// Config controls install-vmaas-host-qemu.
type Config struct {
	Skip             *bool  `yaml:"skip" default:"false" helptext:"If true, skip install-vmaas-host-qemu"`
	Version          string `yaml:"version" default:"10.2.4" helptext:"QEMU release to build from download.qemu.org (KVM nested-virt support needs 10.1.0 or newer)"`
	SHA256           string `yaml:"sha256" helptext:"SHA-256 of qemu-<version>.tar.xz; required for any version other than the pinned default"`
	Jobs             int    `yaml:"jobs" default:"0" helptext:"make -j parallelism; 0 uses nproc"`
	SudoPassword     string `yaml:"sudo_password" envalias:"NICO_VM_SUDO_PASSWORD" secret:"true" helptext:"sudo password for apt and the install into /opt; defaults to ssh.password"`
	FirmwareVersion  string `yaml:"firmware_version" default:"2025.11-3ubuntu7.2" helptext:"Ubuntu qemu-efi-aarch64 package version whose QEMU_EFI.fd the nested-virt hosts boot (edk2 2025.11+ is required at EL2 under KVM nested virtualization; 24.04's 2024.02 faults)"`
	FirmwareSHA256   string `yaml:"firmware_sha256" helptext:"SHA-256 of qemu-efi-aarch64_<firmware_version>_all.deb; required for any version other than the pinned default"`
	WorkingDirectory string `yaml:"working_directory" path:"true" helptext:"NICo VM working directory (bin/vm, state/); defaults to the install-nico-vm-prereqs result. Used to restart the idle vm daemon so the QEMU override is live before deploy-nico-vms"`
}

// Result records what install-vmaas-host-qemu produced.
type Result struct {
	Done    bool   `yaml:"done"`
	Path    string `yaml:"path"`
	Version string `yaml:"version"`
	Skipped bool   `yaml:"skipped"`
	// DropIn is the vm-daemon.service user drop-in that points the vm daemon
	// at Path; it takes effect on the next daemon restart.
	DropIn string `yaml:"drop_in"`
	// Firmware is the edk2 image nested-virt hosts boot (/opt/qemu-efi-aarch64/QEMU_EFI.fd).
	Firmware string `yaml:"firmware"`
	// DaemonRestarted: the idle vm daemon was restarted and runs with the QEMU override.
	DaemonRestarted bool `yaml:"daemon_restarted"`
}
