// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ociregistry

import (
	"strings"
	"testing"
)

func TestShortRegistryHostWithPort(t *testing.T) {
	for _, suffix := range []string{":latest", "@sha256:" + strings.Repeat("a", 64)} {
		raw := "spark-devtech2:5000/nico/devices/board-power-1" + suffix
		ref, err := ParseReference(raw, false)
		if err != nil {
			t.Fatalf("ParseReference(%q): %v", raw, err)
		}
		if ref.Name() != raw || ref.Context().RegistryStr() != "spark-devtech2:5000" {
			t.Fatalf("reference changed: %s", ref.Name())
		}
	}
	registry, err := ParseRegistry("spark-devtech2:5000")
	if err != nil || registry.Name() != "spark-devtech2:5000" {
		t.Fatalf("ParseRegistry: %v, %v", registry, err)
	}
	if _, err := ParseReference("nico/devices/board-power-1:latest", false); err == nil {
		t.Fatal("unqualified reference must still be rejected")
	}
}
