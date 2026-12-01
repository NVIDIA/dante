// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package import_nico_expected_inventory

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"testing"
)

func TestRackBootstrapLeavesLessonDevicesUnimported(t *testing.T) {
	records := []nico.ExpectedResourceSpec{{Kind: nico.ExpectedRackResource}, {Kind: nico.ExpectedMachineResource}, {Kind: nico.ExpectedSwitchResource}, {Kind: nico.ExpectedPowerShelfResource}}
	got, err := selectResourceKinds(records, []string{"expected-rack"})
	if err != nil || len(got) != 1 || got[0].Kind != nico.ExpectedRackResource {
		t.Fatal(got, err)
	}
	for _, kinds := range [][]string{{"expected-rak"}, {"expected-rack", "expected-rack"}} {
		if _, err := selectResourceKinds(records, kinds); err == nil {
			t.Fatalf("invalid selection %v", kinds)
		}
	}
	if _, err := selectResourceKinds(records[:1], []string{"expected-machine"}); err == nil {
		t.Fatal("empty selection accepted")
	}
	got, err = selectResourceKinds(records, nil)
	if err != nil || len(got) != 4 {
		t.Fatal(got, err)
	}
}
