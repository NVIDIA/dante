// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package recovery supplies host boot orchestration through the SSH client.
// Remote mutations inherit that client's explicit dry-run handling.
package recovery

import (
	_ "embed"
	"encoding/base64"
)

//go:embed recovery.py
var source string

// Script adds a shell helper; sudo_cmd is supplied by the caller's SSH script.
var Script = "\ndante_boot_recovery() {\n sudo_cmd python3 - \"$@\" <<'DANTE_BOOT_PY'\nimport base64\nSOURCE = base64.b64decode('" + base64.StdEncoding.EncodeToString([]byte(source)) + "').decode()\nexec(SOURCE)\nDANTE_BOOT_PY\n}\n"
