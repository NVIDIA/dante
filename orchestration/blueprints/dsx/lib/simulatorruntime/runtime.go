// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package simulatorruntime describes the upstream simulator executable and environment contract.
package simulatorruntime

import "fmt"

const LegacyBinary = "/stratumsim"
const InfraSimBinary = "/infrasim"

// WorkshopBF3NICFirmware identifies the modeled BF3 NIC firmware in inventory and discovery.
const WorkshopBF3NICFirmware = "32.43.1008"

func Validate(binary string) error {
	if binary != "" && binary != LegacyBinary && binary != InfraSimBinary {
		return fmt.Errorf("runtime_binary must be /stratumsim or /infrasim")
	}
	return nil
}

func Binary(binary string) string {
	if binary == "" {
		return LegacyBinary
	}
	return binary
}

func Env(binary, suffix string) string {
	if binary == InfraSimBinary {
		return "INFRASIM_" + suffix
	}
	return "STRATUMSIM_" + suffix
}

// BuildSelectionShell inspects the selected source, without guessing from an image tag.
const BuildSelectionShell = `simulator_product=stratumsim
if [ -f crates/infrasim/Cargo.toml ]; then simulator_product=infrasim; fi
`
