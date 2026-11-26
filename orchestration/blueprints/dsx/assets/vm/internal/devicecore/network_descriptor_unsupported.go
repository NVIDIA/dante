// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

//go:build !linux

package devicecore

func checkNetworkDescriptor(int) error {
	return networkError("device network descriptors require Linux", nil)
}
