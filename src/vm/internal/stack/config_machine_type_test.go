// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stack

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/vm/internal/machinespec"
)

func TestDecodeVMMachineType(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "node"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "node", "Image.pkr.hcl"), []byte("# test image\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "vm.yaml")
	config, err := decode(manifest, []byte(`
name: lab
images:
  lab/node:
    build: node
vms:
  host-1:
    image: lab/node
    arch: aarch64
    machine_type: virt,virtualization=on
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := config.VMs["host-1"].MachineType; got != "virt,virtualization=on" {
		t.Errorf("machine_type = %q, want virt,virtualization=on", got)
	}
	// Changing the machine type of an existing guest needs a new guest.
	if effect := stackDiffEffectForMachineField(machinespec.FieldMachineType); effect != stackDiffRecreate {
		t.Errorf("machine type change effect = %q, want %q", effect, stackDiffRecreate)
	}
	if _, err := decode(manifest, []byte(`
name: lab
images:
  lab/node:
    build: node
vms:
  host-1:
    image: lab/node
    machine_type: 35
`)); err == nil {
		t.Error("non-string machine_type was accepted")
	}
}
