// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_dpf

import (
	"fmt"
	"path"
	"strings"
)

// ValidatePath checks a remote path before it is used in example scripts.
func ValidatePath(name, value string) error {
	if !path.IsAbs(value) || path.Clean(value) != value || strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("%s must be a clean absolute remote path", name)
	}
	return nil
}

// ValidateWorkingDirectory limits ownership and cleanup to a dedicated workspace.
func ValidateWorkingDirectory(value string) error {
	if err := ValidatePath("working_directory", value); err != nil {
		return err
	}
	if len(strings.Split(strings.TrimPrefix(value, "/"), "/")) < 3 {
		return fmt.Errorf("working_directory is too broad for DPF lifecycle ownership")
	}
	for _, prefix := range []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/proc", "/run", "/sbin", "/sys", "/usr"} {
		if value == prefix || strings.HasPrefix(value, prefix+"/") {
			return fmt.Errorf("working_directory is under a protected system path")
		}
	}
	return nil
}
