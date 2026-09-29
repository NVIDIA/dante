// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import (
	"strings"
	"testing"

	buildtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestValidateStratumOptions(t *testing.T) {
	validRevision := strings.Repeat("a", 40)
	for _, repo := range []string{"/tmp/repo", "-x", "ext::command", "https://token@gitlab.example.com/repo", "ssh://git:password@gitlab.example.com/repo"} {
		if _, err := validateStratum(StratumOptions{Repository: repo, Revision: validRevision}); err == nil {
			t.Fatalf("accepted %q", repo)
		}
	}
	for _, revision := range []string{"", "main", strings.Repeat("a", 39), strings.Repeat("g", 40), strings.Repeat("A", 40)} {
		if _, err := validateStratum(StratumOptions{Repository: "git@gitlab-master.nvidia.com:dcgm/stratum/stratum.git", Revision: revision}); err == nil {
			t.Fatalf("accepted revision %q", revision)
		}
	}
	options, err := validateStratum(StratumOptions{Repository: "git@gitlab-master.nvidia.com:dcgm/stratum/stratum.git", Revision: validRevision})
	if err != nil {
		t.Fatalf("rejected valid options: %v", err)
	}
	if options.Registry != DefaultRegistry {
		t.Fatalf("expected default registry, got %q", options.Registry)
	}
	if _, err := validateStratum(StratumOptions{Repository: "git@gitlab-master.nvidia.com:dcgm/stratum/stratum.git", Revision: validRevision, Registry: "host/ns';touch /tmp/x"}); err == nil {
		t.Fatal("accepted unsafe registry")
	}
}

func TestBuildStratumSimWrongArchitectureStopsBeforeTransfer(t *testing.T) {
	events := []string{}
	base := fakeRunner(&events, "")
	runner := func(dir, cmd string, args ...string) (string, error) {
		if cmd == "docker" && len(args) > 0 && args[0] == "image" {
			return "linux/amd64", nil
		}
		return base(dir, cmd, args...)
	}
	target := &fakeTarget{events: &events}
	_, err := buildStratumSim(target, runner, buildtypes.StratumOptions{
		Repository: "git@gitlab-master.nvidia.com:dcgm/stratum/stratum.git",
		Revision:   strings.Repeat("a", 40),
	})
	if err == nil || !strings.Contains(err.Error(), "expected linux/arm64") {
		t.Fatalf("expected platform mismatch: %v", err)
	}
	for _, event := range events {
		if event == "sync" || event == "push" {
			t.Fatalf("continued after mismatch: %v", events)
		}
	}
}

func TestBuildStratumSimDryRunDoesNotExecute(t *testing.T) {
	events := []string{}
	executed := false
	runner := func(dir, cmd string, args ...string) (string, error) {
		executed = true
		return "", nil
	}
	target := &fakeTarget{events: &events}
	originalMode := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = originalMode })
	image, err := buildStratumSim(target, runner, buildtypes.StratumOptions{
		Repository: "git@gitlab-master.nvidia.com:dcgm/stratum/stratum.git",
		Revision:   strings.Repeat("a", 40),
	})
	if err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if image != "" {
		t.Fatalf("expected no image reference from dry-run, got %q", image)
	}
	if executed {
		t.Fatal("dry-run executed a local command")
	}
	if len(events) != 0 {
		t.Fatalf("dry-run touched the target: %v", events)
	}
}
