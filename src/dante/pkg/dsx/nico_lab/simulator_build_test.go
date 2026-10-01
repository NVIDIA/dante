// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_lab

import (
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"strings"
	"testing"
)

func TestSimulatorBuildRequiresPinnedRevisionsAndDryRunDoesNotConnect(t *testing.T) {
	r := SimulatorBuildRequest{SourceRoot: "/tmp/separate-simulator", StratumRepository: "ssh://git@example.invalid/stratum.git", StratumRevision: strings.Repeat("a", 40), RMSRepository: "https://example.invalid/rms.git", RMSRevision: strings.Repeat("b", 40), Registry: "registry.example.invalid/lab", BazelPath: "/opt/bazel", Jobs: 4, TimeoutSeconds: 120}
	invalid := r
	invalid.StratumRevision = "main"
	if _, err := NewClient(nil).BuildSimulatorImages(invalid); err == nil {
		t.Fatal("accepted mutable source revision")
	}
	before := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = before })
	result, err := NewClient(nil).BuildSimulatorImages(r)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Planned || result.StratumImage != "registry.example.invalid/lab/stratumsim-remote:"+strings.Repeat("a", 12) || result.RMSImage != "registry.example.invalid/lab/rms-api:"+strings.Repeat("b", 12) {
		t.Fatalf("incorrect build plan: %+v", result)
	}
}

func TestFactoryNetworkBuildIsExplicitAndUsesOperatorRegistry(t *testing.T) {
	before := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = before })
	r := SimulatorBuildRequest{BuildFleetNetwork: true, SourceRoot: "/tmp/operator-factory", StratumRepository: "ssh://git@example.invalid/stratum.git", StratumRevision: strings.Repeat("a", 40), RMSRepository: "https://example.invalid/rms.git", RMSRevision: strings.Repeat("b", 40), Registry: "registry.example.invalid/operator", BazelPath: "bazel", Jobs: 4, TimeoutSeconds: 120}
	got, err := NewClient(nil).BuildSimulatorImages(r)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Planned || got.NetworkImage != "registry.example.invalid/operator/nico-fleet-network:py312-v1" {
		t.Fatalf("missing declared runtime provider: %+v", got)
	}
	r.BuildFleetNetwork = false
	got, err = NewClient(nil).BuildSimulatorImages(r)
	if err != nil || got.NetworkImage != "" {
		t.Fatal("ordinary simulator build unexpectedly includes fleet runtime", err)
	}
}

func TestSimulatorBuildPatchRequiresHashBeforeConnecting(t *testing.T) {
	r := SimulatorBuildRequest{SourceRoot: "/tmp/lab", StratumRepository: "ssh://git@example.invalid/stratum.git", StratumRevision: strings.Repeat("a", 40), RMSRepository: "https://example.invalid/rms.git", RMSRevision: strings.Repeat("b", 40), Registry: "registry.example.invalid/lab", BazelPath: "bazel", Jobs: 4, TimeoutSeconds: 120, StratumPatchPath: "/tmp/fix.patch"}
	if _, err := NewClient(nil).BuildSimulatorImages(r); err == nil {
		t.Fatal("accepted patch without its hash")
	}
	before := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { danteexec.DefaultExecMode = before })
	r.StratumPatchSHA256 = strings.Repeat("c", 64)
	result, err := NewClient(nil).BuildSimulatorImages(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(result.StratumImage, "-patch"+strings.Repeat("c", 12)) || result.StratumPatchSHA256 != r.StratumPatchSHA256 {
		t.Fatalf("patch provenance missing: %+v", result)
	}
}
