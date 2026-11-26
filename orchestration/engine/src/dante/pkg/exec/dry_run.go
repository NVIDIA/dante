// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/secrets"
)

func (c *Cmd) dryRun() error {
	log.Debug(sanitizeRecordString(fmt.Sprintf("DRY RUN: %s %+v", c.Path, c.Args)), "env", sanitizeDryRunEnvironment(c.Env), "dir", sanitizeRecordString(c.Dir))
	if err := writeRecordEvent("exec", c.Path, c.Args); err != nil {
		return err
	}
	return nil
}

func sanitizeDryRunEnvironment(environment []string) []string {
	redacted := make([]string, len(environment))
	for index, entry := range environment {
		name, value, found := strings.Cut(entry, "=")
		if found && value != "" && (secrets.SensitiveName(name) || strings.HasSuffix(name, "_KEY") || strings.HasSuffix(name, "_KEYS")) {
			redacted[index] = name + "=********"
			continue
		}
		redacted[index] = sanitizeRecordString(entry)
	}
	return redacted
}
