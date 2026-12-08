// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// A host BMC serves the AC power cycle of its tray (HPE iLO AuxCycle) only where the DPU BMC proxy's power follower
// stops the tray's DPU with its host: the units the proxy is configured for. Their host BMCs power the host on again
// and answer after a settle time that is longer than two polls of the follower and at most 40 seconds: the BMC's
// backend gives the settle time and the power-on after it 45 seconds together, below a Redfish client's 60-second
// request timeout. Every other BMC keeps rejecting the cycle, the CSC host's included: nothing stops its DPU.
func TestOnlyTheFollowedHostBMCsServeTheACPowerCycle(t *testing.T) {
	proxy := readAsset(t, "assets/site/configure-dsx-dpu-bmc-proxy.sh")
	followed := map[string]bool{}
	for _, match := range regexp.MustCompile(`(?m)^  "([a-z0-9-]+)-dpu-bmc `).FindAllStringSubmatch(proxy, -1) {
		followed[match[1]+"-host-bmc"] = true
	}
	if len(followed) != 4 {
		t.Fatalf("the proxy follows %d units, want 4: %v", len(followed), followed)
	}
	if !strings.Contains(proxy, `"host": name.removesuffix("-dpu-bmc") + "-host"`) {
		t.Fatal("the proxy no longer derives each unit's host from its DPU BMC's name; update this test")
	}
	found := 0
	for name, vm := range readStack(t) {
		var spec struct {
			Env map[string]struct {
				Value string `yaml:"value"`
			} `yaml:"env"`
		}
		encoded, err := yaml.Marshal(vm)
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(encoded, &spec); err != nil {
			t.Fatal(err)
		}
		settle, set := spec.Env["BMC_TRAY_POWER_SETTLE_SECONDS"]
		if !followed[name] {
			if set {
				t.Errorf("%s sets BMC_TRAY_POWER_SETTLE_SECONDS, but no power follower stops a DPU with its host", name)
			}
			continue
		}
		found++
		seconds, err := strconv.Atoi(settle.Value)
		if err != nil || spec.Env["BMC_MACHINE_ROLE"].Value != "host" {
			t.Errorf("%s: BMC_TRAY_POWER_SETTLE_SECONDS = %q on role %q, want seconds on a host BMC", name, settle.Value,
				spec.Env["BMC_MACHINE_ROLE"].Value)
			continue
		}
		// The follower lists the machines, sleeps 2 s and lists again; a listing has taken 8 to 11 s on a full site.
		if seconds < 25 || seconds > 40 {
			t.Errorf("%s: settle time %d s, want 25 to 40", name, seconds)
		}
		if !strings.HasPrefix(spec.Env["BMC_HARDWARE_PROFILE"].Value, "hpe_") {
			t.Errorf("%s: the settle time is for iLO's AuxCycle, but the profile is %q", name, spec.Env["BMC_HARDWARE_PROFILE"].Value)
		}
	}
	if found != len(followed) {
		t.Errorf("found %d followed host BMCs in the stack, want %d", found, len(followed))
	}
}
