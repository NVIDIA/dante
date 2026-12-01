// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package types

import "testing"

func TestRackImagesConfigured(t *testing.T) {
	insecure := false
	var absent *RackImages
	if absent.Configured() || (&RackImages{RegistryInsecure: &insecure}).Configured() {
		t.Fatal("defaulted settings selected a rack image build")
	}
	if !(&RackImages{Builder: "workshop"}).Configured() {
		t.Fatal("partial build input must go through validation")
	}
	insecure = true
	if !(&RackImages{RegistryInsecure: &insecure}).Configured() {
		t.Fatal("explicit insecure registry setting must go through validation")
	}
}
