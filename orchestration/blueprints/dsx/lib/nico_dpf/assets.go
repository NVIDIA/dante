// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nico_dpf supplies the DPF stack and DPU image inputs. Shared VM
// assets, archive assembly, and lifecycle support belong to nico_vm.
package nico_dpf

import (
	"embed"
	"io/fs"
)

//go:embed all:assets
var assets embed.FS

// Assets returns the DPF profile inputs for composition with shared VM assets.
func Assets() (fs.FS, error) { return fs.Sub(assets, "assets") }
