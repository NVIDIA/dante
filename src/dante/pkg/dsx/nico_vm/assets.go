// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"embed"
)

// managedHostAssets contains source inputs only. Generated VM disks, Packer
// manifests, caches, and runtime state must never be added to this tree.
//
//go:embed all:assets/nico-local
var managedHostAssets embed.FS

// AdminFabricScript returns the shared host-to-router setup used before ARM64 PXE boot.
