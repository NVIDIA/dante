// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nativeqemu

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManagedFrontendWithAbsoluteEmulatorOverride(t *testing.T) {
	root := t.TempDir()
	override := "/opt/qemu/bin/qemu-system-aarch64"
	got, err := resolve(root, override)
	if err != nil || got != override {
		t.Fatalf("unmanaged: %q %v", got, err)
	}
	directory := filepath.Join(root, "current", "bin")
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	expected := filepath.Join(directory, "qemu-system-aarch64")
	if err := os.WriteFile(expected, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	got, err = resolve(root, override)
	if err != nil || got != expected {
		t.Fatalf("managed: %q %v", got, err)
	}
}
