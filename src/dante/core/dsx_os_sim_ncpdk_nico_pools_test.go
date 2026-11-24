// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"os"
	"regexp"
	"testing"
)

// nico-api stops at startup when one of its mandatory resource pools is not defined ("resource pool 'vpc-vni'
// missing or full. edit config file and restart"): lo-ip, vlan-id, vni and vpc-vni in the NICo version the
// example's render deploys. The example's NICo site file defines each with at least one range.
func TestDsxOsSimNcpdkExampleNICoSiteFileHasMandatoryPools(t *testing.T) {
	data, err := os.ReadFile("../../../docs/examples/dsx/dsx-os-sim-ncpdk/site-files/carbide-api/carbide-api-site-config.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, pool := range []string{"lo-ip", "vlan-id", "vni", "vpc-vni"} {
		table := regexp.MustCompile(`(?m)^\[pools\.` + regexp.QuoteMeta(pool) + `\]\n(?:[^\[\n].*\n)*?ranges = \[\s*\{`)
		if !table.Match(data) {
			t.Errorf("the NICo site file has no [pools.%s] with a range", pool)
		}
	}
}
