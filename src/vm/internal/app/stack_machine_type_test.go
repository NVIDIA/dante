// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package app

import (
	"context"
	vmstack "github.com/nvidia/dante/src/vm/internal/stack"
	"testing"
	"time"
)

func TestStackResolutionPreservesNestedMachineType(t *testing.T) {
	s := stackApplication{config: StackServiceConfig{HostArchitecture: "arm64"}}
	spec, err := s.resolveMachineSpec(context.Background(), vmstack.Config{Name: "test"}, "host", vmstack.VMConfig{Arch: "aarch64", MachineType: "virt,virtualization=on"}, "host-test", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if spec.MachineType != "virt,virtualization=on" {
		t.Fatalf("machine type lost in stack resolution: %q", spec.MachineType)
	}
}

func TestStackResolutionPreservesNetworkBoot(t *testing.T) {
	s := stackApplication{config: StackServiceConfig{HostArchitecture: "arm64"}}
	spec, err := s.resolveMachineSpec(context.Background(), vmstack.Config{Name: "test"}, "host", vmstack.VMConfig{Arch: "aarch64", NetworkBoot: "http"}, "host-test", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if machine := machineFromResolvedSpec(spec, time.Time{}); spec.NetworkBoot != "http" || machine.NetworkBoot != "http" {
		t.Fatalf("network boot lost in stack resolution: spec %q, machine %q", spec.NetworkBoot, machine.NetworkBoot)
	}
}
