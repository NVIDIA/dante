// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/vm/internal/machinespec"
)

func TestDecodeVMNetworkBoot(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "node"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "node", "Image.pkr.hcl"), []byte("# test image\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "vm.yaml")
	stackFile := func(vmFields string) []byte {
		return []byte("version: \"0.5\"\nname: lab\nvms:\n  host-1:\n    image: lab/node\n" + vmFields)
	}
	config, err := decode(manifest, stackFile("    network_boot: http\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := config.VMs["host-1"].NetworkBoot; got != "http" {
		t.Errorf("network_boot = %q, want http", got)
	}
	normalized, err := Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := decode(manifest, normalized)
	if err != nil {
		t.Fatalf("decode normalized stack: %v\n%s", err, normalized)
	}
	if got := reloaded.VMs["host-1"].NetworkBoot; got != "http" {
		t.Errorf("network_boot after round trip = %q, want http\n%s", got, normalized)
	}
	unset, err := decode(manifest, stackFile(""))
	if err != nil {
		t.Fatal(err)
	}
	if got := unset.VMs["host-1"].NetworkBoot; got != "" {
		t.Errorf("unset network_boot = %q, want empty", got)
	}
	if normalized, err = Marshal(unset); err != nil || strings.Contains(string(normalized), "network_boot") {
		t.Errorf("unset network_boot was written: %v\n%s", err, normalized)
	}
	// The firmware network boot path is fixed at guest creation.
	if effect := stackDiffEffectForMachineField(machinespec.FieldNetworkBoot); effect != stackDiffRecreate {
		t.Errorf("network boot change effect = %q, want %q", effect, stackDiffRecreate)
	}
	_, err = decode(manifest, stackFile("    network_boot: pxe\n"))
	if err == nil || !strings.Contains(err.Error(), `network_boot "pxe" is unsupported`) {
		t.Errorf("unknown network_boot error = %v", err)
	}
	if _, err := decode(manifest, stackFile("    network_boot: true\n")); err == nil {
		t.Error("non-string network_boot was accepted")
	}
}
