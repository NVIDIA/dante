// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package prepare_nico_simulator_inventory

import factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"

type Config struct {
	factorytypes.InventoryRequest `yaml:",inline"`
	Skip                          *bool `yaml:"skip" default:"false" helptext:"Skip simulator inventory preparation"`
}
type Result = factorytypes.InventoryResult
