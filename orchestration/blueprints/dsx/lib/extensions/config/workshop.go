// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"fmt"
	workshoptypes "github.com/nvidia/dante/src/dante/pkg/dsx/workshop/types"
	"github.com/nvidia/dante/src/dante/tasks"
)

func normalizeDsxWorkshopConfig(literal string, config *tasks.WorkflowConfig) error {
	legacy, err := workshoptypes.LegacyConfig(literal)
	if err != nil {
		return fmt.Errorf("failed to read workshop configuration: %w", err)
	}
	if legacy != nil {
		config.Global.DSXWorkshop = *legacy
	}
	return nil
}
