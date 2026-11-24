// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGeneratedReportSuffixAndOverride(t *testing.T) {
	suffix, err := generateRandomSuffix()
	if err != nil || !validReportSuffix(suffix) {
		t.Fatalf("invalid suffix %q: %v", suffix, err)
	}
	const fixed = "abcdefghijkl0123"
	config := WorkflowConfig{}
	config.Global.WorkspaceDir = t.TempDir()
	config.Global.Reporter.Suffix = fixed
	resolved, err := config.ResolveReportPaths(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(filepath.Base(resolved.ReportDir), "-"+fixed) {
		t.Fatal("explicit suffix was not preserved")
	}
	config.Global.Reporter.Suffix = "invalid"
	if _, err := config.ResolveReportPaths(time.Now()); err == nil {
		t.Fatal("invalid suffix accepted")
	}
}
