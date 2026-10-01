// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"regexp"
	"strings"
)

// ValidateBMCSource validates both stack profiles before remote work begins.
func ValidateBMCSource(source BMCSourceConfig) error {
	if source.SourcePath != "" {
		if err := ValidatePath("bmc.source_path", source.SourcePath); err != nil {
			return err
		}
		if source.Repository != "" {
			return fmt.Errorf("bmc.source_path and bmc.repository are mutually exclusive")
		}
	}
	if source.Revision != "" && !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(source.Revision) {
		return fmt.Errorf("bmc.revision must be a full lowercase 40-character source commit")
	}
	if source.Repository != "" {
		if strings.HasPrefix(source.Repository, "-") || strings.ContainsAny(source.Repository, "\x00\r\n\t ") {
			return fmt.Errorf("bmc.repository must be a non-empty Git URL without whitespace or option prefixes")
		}
		if source.Revision == "" {
			return fmt.Errorf("bmc.repository requires bmc.revision")
		}
	}
	return nil
}
