// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"os"
	"path"
	"runtime"
	"strings"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

const defaultBundledToolDirectory = "/dante/src/nico-vm-tools"

func bundledToolDirectory() string {
	if directory := strings.TrimSpace(os.Getenv("DANTE_NICO_VM_TOOLS_DIR")); directory != "" {
		return path.Clean(directory)
	}
	return defaultBundledToolDirectory
}

func bundledVMBinaryPathForArchitecture(architecture string) string {
	return path.Join(bundledToolDirectory(), "linux-"+architecture, "vm")
}

func normalizeLinuxArchitecture(machine string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(machine)) {
	case "x86_64", "amd64":
		return "amd64", nil
	case "aarch64", "arm64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("NICo VM hosting requires Linux amd64 or arm64, got architecture %q", machine)
	}
}

func (c Client) bundledVMBinaryPathForTarget() (string, error) {
	architecture, err := c.targetArchitecture()
	if err != nil {
		return "", err
	}
	return bundledVMBinaryPathForArchitecture(architecture), nil
}

func (c Client) targetArchitecture() (string, error) {
	machine := runtime.GOARCH
	if dante_exec.DefaultExecMode != "dry-run" {
		output, err := c.run(`[ "$(uname -s)" = Linux ] || { echo "NICo VM hosting requires Linux" >&2; exit 1; }
printf 'DANTE_NICO_VM_HOST_ARCH=%s\n' "$(uname -m)"
`)
		if err != nil {
			return "", fmt.Errorf("detect NICo VM host architecture: %w", err)
		}
		machine = markerValue(output, "DANTE_NICO_VM_HOST_ARCH")
	}
	architecture, err := normalizeLinuxArchitecture(machine)
	if err != nil {
		return "", err
	}
	return architecture, nil
}
