// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package devicecore

import (
	"syscall"
	"unsafe"
)

func checkNetworkDescriptor(fd int) error {
	var features uint32
	// #nosec G103 -- TUNGETFEATURES writes one uint32 to this audited ioctl buffer.
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TUNGETFEATURES, uintptr(unsafe.Pointer(&features))); errno != 0 {
		return networkError("device network descriptor is not a TAP", errno)
	}
	return nil
}
