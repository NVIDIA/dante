// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_dpf

import "strings"

// StageArchiveCommand extracts a streamed archive into its content-addressed directory.
// The calling task runs the returned command through its SSH client.
func StageArchiveCommand(target string) string {
	script := `set -euo pipefail
target=` + quote(target) + `
if [ -f "$target/.complete" ]; then cat >/dev/null; exit 0; fi
temporary="$target.tmp.$$"
trap 'rm -rf -- "$temporary"' EXIT
install -d -m 0755 "$temporary"
tar -xzf - -C "$temporary"
touch "$temporary/.complete"
test ! -e "$target" || { echo 'incomplete DPF snapshot already exists' >&2; exit 1; }
mv "$temporary" "$target"
`
	return "bash -c " + quote(script)
}

func quote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }
