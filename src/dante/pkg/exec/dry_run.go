// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/log"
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
		switch name {
		case "DSX_NVCR_KEY", "NGC_CLI_API_KEY", "NGC_PERSONAL_API_KEY", "DANTE_NGC_API_KEY", "DANTE_DSX_NGC_KEY", "DANTE_CHART_NGC_KEY", "DANTE_CHART_SOURCE_KEYS", "NGC_LAUNCHLAYER_API_KEY", "NGC_EXCHANGE_API_KEY":
			if found && value != "" {
				redacted[index] = name + "=********"
				continue
			}
		}
		redacted[index] = sanitizeRecordString(entry)
	}
	return redacted
}
