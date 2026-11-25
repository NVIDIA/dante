// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExpectedInventoryFileRejectsMalformedAndSecretBearingInput(t *testing.T) {
	for _, data := range []string{`[]`, `[{"BadField":"private-secret"}]`, `[{"Kind":"expected-machine"}] {}`, `{"password":"private-secret"}`} {
		p := filepath.Join(t.TempDir(), "inventory.json")
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := ReadExpectedInventory(p)
		if err == nil {
			t.Fatalf("accepted invalid manifest %s", data)
		}
		if strings.Contains(err.Error(), "private-secret") {
			t.Fatal("error leaked manifest data")
		}
	}
}
