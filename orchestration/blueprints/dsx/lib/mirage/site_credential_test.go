// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"fmt"
	"testing"
)

func TestCredentialVersion(t *testing.T) {
	record := func(data string) string {
		return fmt.Sprintf(`{"data":{"metadata":{"version":3},"data":%s}}`, data)
	}
	for _, tc := range []struct {
		name, raw           string
		version             int
		initialize, invalid bool
	}{
		{"absent", "null", 0, true, false},
		{"stock placeholder", record(`{"UsernamePassword":{"username":"","password":""}}`), 3, true, false},
		{"established", record(`{"UsernamePassword":{"username":"admin","password":"existing"}}`), 0, false, false},
		{"missing field", record(`{"UsernamePassword":{"username":""}}`), 0, false, true},
		{"partial credential", record(`{"UsernamePassword":{"username":"admin","password":""}}`), 0, false, true},
		{"different type", record(`{"Other":{"value":"existing"}}`), 0, false, true},
		{"invalid response", "{}", 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			version, initialize, err := credentialVersion([]byte(tc.raw))
			if version != tc.version || initialize != tc.initialize || (err != nil) != tc.invalid {
				t.Fatalf("got version %d, initialize %t, error %v", version, initialize, err)
			}
		})
	}
}
