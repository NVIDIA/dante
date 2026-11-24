// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package pinned holds the shell helpers that DANTE's remote scripts use for
// pinned downloads: fetch a file by URL into a cache, check its SHA-256, and
// take a member from a tar archive.
package pinned

import (
	_ "embed"
	"strings"
)

//go:embed pinned.sh
var helpers string

// With returns script with the pinned_fetch and pinned_member functions
// defined first. The script's own first line, such as a shebang, stays a
// comment.
func With(script string) string {
	return strings.TrimRight(helpers, "\n") + "\n\n" + script
}
