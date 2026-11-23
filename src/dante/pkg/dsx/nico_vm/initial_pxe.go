// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

//go:embed assets/adapter/initial-pxe.py
var initialPXEScript string

// ReserveInitialPXERetry checks the owned VM's failed firmware boot and fences
// one retry per VM identity before the caller submits a NICo power request.
func (c Client) ReserveInitialPXERetry(workingDirectory, hostName, coreMachineID string) (bool, error) {
	if err := ValidateWorkingDirectory(workingDirectory); err != nil {
		return false, err
	}
	if !regexp.MustCompile(`^nico-local-dpf-host-[123]$`).MatchString(hostName) || strings.TrimSpace(coreMachineID) == "" {
		return false, fmt.Errorf("initial PXE retry requires a modeled host and exact Core Machine id")
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return false, danteexec.RecordActionEvent("reserve guarded initial PXE retry", map[string]any{"host": hostName, "working_directory": workingDirectory})
	}
	output, err := c.runWithEnv("python3 -c "+shellQuote(initialPXEScript), map[string]string{
		"DANTE_PXE_WORKING_DIRECTORY": workingDirectory, "DANTE_PXE_HOST": hostName, "DANTE_PXE_CORE_MACHINE_ID": coreMachineID,
	})
	if err != nil {
		return false, err
	}
	return strings.Contains(output, "DANTE_INITIAL_PXE_RETRY=reserved"), nil
}
