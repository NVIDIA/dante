// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package qemu

import "testing"

func TestRootDiskDeviceDefaultsToVirtio(t *testing.T) {
	for _, model := range []string{"", "virtio-blk-pci"} {
		if got := rootDiskDevice(StartRequest{DiskModel: model, SMBIOSSerial: "020000030004"}); got != "virtio-blk-pci" {
			t.Errorf("rootDiskDevice(%q) = %q, want virtio-blk-pci", model, got)
		}
	}
}

// NVMe presents the blank disk as /dev/nvme0n1, which is what tenant OS
// installers (the NKE qcow imager scans /dev/nvme* and /dev/sd* only) expect.
// QEMU requires a serial on nvme devices; it follows the SMBIOS serial so the
// guest identity is stable, and falls back to the machine ID.
func TestRootDiskDeviceNVMeCarriesASerial(t *testing.T) {
	if got := rootDiskDevice(StartRequest{DiskModel: "nvme", SMBIOSSerial: "020000030004"}); got != "nvme,serial=020000030004" {
		t.Errorf("nvme with SMBIOS serial = %q", got)
	}
	if got := rootDiskDevice(StartRequest{DiskModel: "nvme", ID: "a5974072-2b30-4199-8c36-e8466f111b19"}); got != "nvme,serial=a5974072-2b30-4199-8" {
		t.Errorf("nvme without SMBIOS serial = %q (want the machine ID truncated to 20 chars)", got)
	}
}
