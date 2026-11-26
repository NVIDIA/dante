// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package clock

import (
	"strings"
	"time"
)

var executionMode string

// SetExecutionMode sets the process execution mode used for time behavior.
func SetExecutionMode(mode string) {
	executionMode = strings.TrimSpace(mode)
}

// Now returns wall-clock time in standard mode and a fixed time in dry-run mode.
func Now() time.Time {
	if isDryRun() {
		return time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	}
	return time.Now()
}

func isDryRun() bool {
	mode := executionMode
	return mode == "dry-run" || mode == "record"
}
