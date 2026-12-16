// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"regexp"
	"testing"

	"gopkg.in/yaml.v3"
)

// The Redfish ID of a host system NIC in each bmc-mock host profile the site uses.
var hostSystemNICIDByProfile = map[string]string{
	"supermicro_x13":            "1",
	"hpe_proliant_dl380a_gen11": "DA000000",
}

// csc-host's BMC is the Supermicro X13 profile cscHostAutoImage expects; every other host BMC stays HPE. The hardware
// contract check reads each host's system NIC at the ID its BMC's profile gives it.
func TestHostBMCProfilesMatchTheContractCheck(t *testing.T) {
	want := map[string]string{"csc": "supermicro_x13", "dhs": "hpe_proliant_dl380a_gen11",
		"dh": "hpe_proliant_dl380a_gen11", "dh2": "hpe_proliant_dl380a_gen11", "dh3": "hpe_proliant_dl380a_gen11"}
	script := readAsset(t, "assets/site/check-dsx-new-hardware-contracts.sh")
	table := regexp.MustCompile(`(?m)^declare -A host_system_nic_id=\((.*)\)$`).FindStringSubmatch(script)
	if table == nil {
		t.Fatal("check-dsx-new-hardware-contracts.sh has no host_system_nic_id table")
	}
	nicIDs := map[string]string{}
	for _, entry := range regexp.MustCompile(`\[(\w+)\]=(\S+)`).FindAllStringSubmatch(table[1], -1) {
		nicIDs[entry[1]] = entry[2]
	}
	stack := readStack(t)
	for role, profile := range want {
		var spec struct {
			Env map[string]struct {
				Value string `yaml:"value"`
			} `yaml:"env"`
		}
		encoded, err := yaml.Marshal(stack[role+"-host-bmc"])
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(encoded, &spec); err != nil {
			t.Fatal(err)
		}
		if got := spec.Env["BMC_HARDWARE_PROFILE"].Value; got != profile {
			t.Errorf("%s-host-bmc: BMC_HARDWARE_PROFILE = %q, want %q", role, got, profile)
		}
		if got := nicIDs[role]; got != hostSystemNICIDByProfile[profile] {
			t.Errorf("contract check reads %s's system NIC at %q, want %q for %s", role, got,
				hostSystemNICIDByProfile[profile], profile)
		}
	}
	if len(nicIDs) != len(want) {
		t.Errorf("contract check names %d hosts, want %d", len(nicIDs), len(want))
	}
}
