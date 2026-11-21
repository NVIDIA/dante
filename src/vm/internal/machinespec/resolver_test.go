// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package machinespec

import (
	"errors"
	"slices"
	"testing"

	"github.com/nvidia/dante/src/vm/internal/diagnostic"
	"github.com/nvidia/dante/src/vm/internal/domain"
)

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

func TestResolveNetworkBootOverride(t *testing.T) {
	resolved, err := Resolve(Input{
		ID: "m-1", Name: "host-1", Source: SourceStack, HostArchitecture: "arm64",
		Overrides: Overrides{NetworkBoot: "http", Source: SourceStack},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.NetworkBoot != "http" || resolved.Provenance.Fields[FieldNetworkBoot] != SourceStack {
		t.Errorf("network boot = %q (%q), want http from stack", resolved.NetworkBoot, resolved.Provenance.Fields[FieldNetworkBoot])
	}
	unset, err := Resolve(Input{ID: "m-2", Name: "host-2", Source: SourceStack, HostArchitecture: "arm64"})
	if err != nil {
		t.Fatal(err)
	}
	if unset.NetworkBoot != "" || unset.Provenance.Fields[FieldNetworkBoot] != SourcePlatform {
		t.Errorf("unset network boot = %q (%q), want platform default", unset.NetworkBoot, unset.Provenance.Fields[FieldNetworkBoot])
	}
	_, err = Resolve(Input{ID: "m-3", Name: "host-3", Source: SourceStack, Overrides: Overrides{NetworkBoot: "pxe"}})
	var invalid *diagnostic.Error
	if !errors.As(err, &invalid) || invalid.Code != diagnostic.CodeInvalidInput {
		t.Errorf("unknown network boot error = %v, want invalid input", err)
	}
}

func TestMachineDifferencesDetectNetworkBoot(t *testing.T) {
	spec := ResolvedMachineSpec{ID: "m-1", Name: "host-1", NetworkBoot: "http"}
	machine := domain.Machine{ID: "m-1", Name: "host-1", NetworkBoot: "http"}
	if differences := MachineDifferences(spec, machine); len(differences) != 0 {
		t.Fatalf("matching machine differences = %v", differences)
	}
	machine.NetworkBoot = ""
	if differences := MachineDifferences(spec, machine); !slices.Equal(differences, []Field{FieldNetworkBoot}) {
		t.Errorf("differences = %v, want only %q", differences, FieldNetworkBoot)
	}
	machine = domain.Machine{ID: "m-1", Name: "host-1", MachineType: "virt"}
	spec = ResolvedMachineSpec{ID: "m-1", Name: "host-1"}
	if differences := MachineDifferences(spec, machine); !slices.Equal(differences, []Field{FieldMachineType}) {
		t.Errorf("machine type differences = %v, want only %q", differences, FieldMachineType)
	}
}
