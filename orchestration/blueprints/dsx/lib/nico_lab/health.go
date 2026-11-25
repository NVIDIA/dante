// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	_ "embed"
	"strconv"
)

// HardwareHealthCheckCompatibility patches the HTTP probe in a managed lab worktree.
func HardwareHealthCheckCompatibility(enabled bool) string {
	if !enabled {
		return ""
	}
	return `health_check = root / 'helm-prereqs/health-check.sh'
content = health_check.read_text()
old = '"http://localhost:9009/"'
new = '"http://localhost:9009/livez"'
if content.count(old) == 1 and new not in content:
    health_check.write_text(content.replace(old, new, 1))
elif old in content or content.count(new) != 1:
    raise RuntimeError('expected one recognized NICo hardware-health HTTP check')
`
}

//go:embed plaintext_rms_health.py
var plaintextRMSHealth string

func plaintextRMSHealthCompatibility(endpoint string) string {
	return plaintextRMSHealth + "\nconfigure_plaintext_rms_check(root, " + strconv.Quote(endpoint) + ")\n"
}
