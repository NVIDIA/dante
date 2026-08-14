// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package nico_lab

import "fmt"

func freeDiskGB(string) (uint64, error) {
	return 0, fmt.Errorf("NICo build-host disk validation is supported on Linux and macOS")
}
