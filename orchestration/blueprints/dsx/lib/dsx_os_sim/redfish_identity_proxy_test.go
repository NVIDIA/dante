// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"os"
	"os/exec"
	"testing"
)

// NICo ingests a power shelf only from a Lite-On BMC; the rack's proxy presents InfraSim's Vera Rubin shelves as one.
func TestRedfishIdentityProxyPresentsLiteOnPowerShelves(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required for the Redfish identity proxy tests")
	}
	command := exec.Command("python3", "testdata/redfish_identity_proxy_test.py", "-v")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Redfish identity proxy tests failed: %v\n%s", err, output)
	}
}
