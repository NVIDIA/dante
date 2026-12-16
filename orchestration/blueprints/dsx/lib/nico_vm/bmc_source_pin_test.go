// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"io/fs"
	"strings"
	"testing"
)

// source.env names the bmc-mock source the adapter builds against; the image cache, catalog and identity checks use
// DefaultBMCSourceRepository and DefaultBMCSourceRevision. A pin move changes them together.
func TestBMCSourcePinMatchesTheDefaults(t *testing.T) {
	data, err := fs.ReadFile(managedHostAssets, bmcAdapterSourcePin)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
			values[key] = value
		}
	}
	if got := values["BMC_SOURCE_REPOSITORY"]; got != DefaultBMCSourceRepository {
		t.Errorf("source.env BMC_SOURCE_REPOSITORY = %q, want DefaultBMCSourceRepository %q", got,
			DefaultBMCSourceRepository)
	}
	if got := values["BMC_SOURCE_REVISION"]; got != DefaultBMCSourceRevision {
		t.Errorf("source.env BMC_SOURCE_REVISION = %q, want DefaultBMCSourceRevision %q", got,
			DefaultBMCSourceRevision)
	}
}
