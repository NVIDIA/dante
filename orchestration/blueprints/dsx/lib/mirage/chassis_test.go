// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import "testing"

func TestConnectXAddressPlan(t *testing.T) {
	for _, tc := range []struct {
		second string
		valid  bool
	}{
		{"198.19.64.12/24", true}, {"198.19.64.11/24", false}, {"198.19.64.255/24", false},
		{"198.19.64.0/24", false}, {"198.19.65.12/24", false}, {"198.19.64.12/23", false},
	} {
		err := ValidateConnectX(map[string]string{"a": "198.19.64.11/24", "b": tc.second}, "198.19.0.0/20")
		if (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.second, err)
		}
	}
	if ValidateConnectX(map[string]string{"a": "198.19.64.11/24"}, "198.19.64.128/25") == nil {
		t.Fatal("accepted overlapping site subnet")
	}
}
