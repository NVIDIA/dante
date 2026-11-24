// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"regexp"
	"strings"
	"testing"
)

// The DPU router image is built with mmdebstrap from the live Debian trixie archive, which keeps only the newest
// version of each package. A pin that a point release replaced makes the build fail ("Version '20250419' for
// 'ca-certificates' was not found", Debian 13.8). The lock must name the versions trixie serves.
func TestDebianRouterLockPinsTrixiePointRelease(t *testing.T) {
	content, err := assets.ReadFile("assets/site/debian-router.packages")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"ca-certificates": "20250419+deb13u1",
		"frr":             "10.3-3+deb13u1",
		"iproute2":        "6.15.0-1",
		"nftables":        "1.1.3-1",
		"procps":          "2:4.0.4-9",
	}
	entry := regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]*=[A-Za-z0-9][A-Za-z0-9.+:~_-]*$`)
	got := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		if !entry.MatchString(line) {
			t.Fatalf("invalid lock entry %q", line)
		}
		name, version, _ := strings.Cut(line, "=")
		got[name] = version
	}
	if len(got) != len(want) {
		t.Fatalf("lock has %d entries, want %d: %v", len(got), len(want), got)
	}
	for name, version := range want {
		if got[name] != version {
			t.Errorf("%s pinned at %q, want %q", name, got[name], version)
		}
	}
}
