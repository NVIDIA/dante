// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package machinespec

import "testing"

func TestResolveMachineTypeOverride(t *testing.T) {
	resolved, err := Resolve(Input{
		ID: "m-1", Name: "host-1", Source: SourceStack, HostArchitecture: "arm64",
		Overrides: Overrides{Arch: "aarch64", MachineType: "virt,virtualization=on", Source: SourceStack},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.MachineType != "virt,virtualization=on" {
		t.Errorf("MachineType = %q, want virt,virtualization=on", resolved.MachineType)
	}
	if resolved.Provenance.Fields[FieldMachineType] != SourceStack {
		t.Errorf("machine type provenance = %q, want %q", resolved.Provenance.Fields[FieldMachineType], SourceStack)
	}
	unset, err := Resolve(Input{ID: "m-2", Name: "host-2", Source: SourceStack, HostArchitecture: "arm64"})
	if err != nil {
		t.Fatal(err)
	}
	if unset.MachineType != "" || unset.Provenance.Fields[FieldMachineType] != SourcePlatform {
		t.Errorf("unset machine type = %q (%q), want platform default", unset.MachineType, unset.Provenance.Fields[FieldMachineType])
	}
	if _, err := Resolve(Input{ID: "m-3", Name: "host-3", Source: SourceStack, Overrides: Overrides{MachineType: "virt, virtualization=on"}}); err == nil {
		t.Error("machine type with whitespace was accepted")
	}
}
