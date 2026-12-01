// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_lab

import (
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"os"
	"path/filepath"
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

// Exercise repository-rule Git access with a real local mirror. Build commands
// are replaced so this regression test never compiles or contacts a registry.
func TestSimulatorBuildScopesPrivateDependencyGitConfig(t *testing.T) {
	for _, product := range []string{"stratumsim", "infrasim"} {
		t.Run(product, func(t *testing.T) {
			dir := t.TempDir()
			origin := filepath.Join(dir, "origin")
			if err := os.Mkdir(origin, 0755); err != nil {
				t.Fatal(err)
			}
			outputGuardGit(t, origin, "init")
			for name, content := range map[string]string{".bazelversion": "9.2.0\n", "Dockerfile": "FROM scratch AS builder\n"} {
				if err := os.WriteFile(filepath.Join(origin, name), []byte(content), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if product == "infrasim" {
				if err := os.MkdirAll(filepath.Join(origin, "crates/infrasim"), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(origin, "crates/infrasim/Cargo.toml"), []byte("[package]\nname=\"infrasim\"\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			outputGuardGit(t, origin, "add", ".")
			outputGuardGit(t, origin, "commit", "-m", "fixture")
			revision := strings.TrimSpace(outputGuardGit(t, origin, "rev-parse", "HEAD"))
			config := filepath.Join(dir, "private gitconfig")
			outputGuardGit(t, origin, "config", "--file", config, "url.file://"+origin+".insteadOf", "https://private.invalid/dependency")
			bashEnv := filepath.Join(dir, "bash-env")
			if err := os.WriteFile(bashEnv, []byte(`
uname() { if [ "$1" = -s ]; then echo Linux; else echo aarch64; fi; }
docker() { :; }
mold() { :; }
timeout() { if [ "$1" = -k ]; then shift 2; fi; shift; "$@"; }
`), 0600); err != nil {
				t.Fatal(err)
			}
			bazel := filepath.Join(dir, "bazel")
			if err := os.WriteFile(bazel, []byte(`#!/bin/bash
set -eu
if [ "$1" = --version ]; then echo 'bazel 9.2.0'; exit; fi
[[ "$*" == *"//bazel/images:${SIMULATOR_EXPECTED_PRODUCT}_image_oci_tarball_linux_arm64"* ]]
repo_config=
for arg in "$@"; do
 case "$arg" in --repo_env=GIT_CONFIG_GLOBAL=*) repo_config="${arg#--repo_env=GIT_CONFIG_GLOBAL=}" ;; esac
done
[ -n "$repo_config" ] && [ "$repo_config" = "$GIT_CONFIG_GLOBAL" ]
# Model Bazel's isolated repository environment, accepting only explicit inputs.
env -i PATH="$PATH" GIT_CONFIG_GLOBAL="$repo_config" git ls-remote https://private.invalid/dependency HEAD >"$SIMULATOR_MIRROR_TRACE"
`), 0755); err != nil {
				t.Fatal(err)
			}
			trace := filepath.Join(dir, "trace")
			t.Setenv("SIMULATOR_EXPECTED_PRODUCT", product)
			t.Setenv("BASH_ENV", bashEnv)
			t.Setenv("SIMULATOR_MIRROR_TRACE", trace)
			t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "unchanged-host-config"))
			previous := danteexec.DefaultExecMode
			danteexec.DefaultExecMode = "standard"
			t.Cleanup(func() { danteexec.DefaultExecMode = previous })
			_, err := NewLocalClient().BuildSimulatorImages(SimulatorBuildRequest{
				SourceRoot: filepath.Join(dir, "checkouts"), StratumRepository: origin, RMSRepository: origin,
				StratumRevision: revision, RMSRevision: revision, Registry: "localhost:5000/test",
				BazelPath: bazel, GitConfigPath: config, Jobs: 1, TimeoutSeconds: 30,
			})
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(trace)
			if err != nil || !strings.Contains(string(data), revision) {
				t.Fatalf("mirror lookup failed: %s, %v", data, err)
			}
			if os.Getenv("GIT_CONFIG_GLOBAL") != filepath.Join(dir, "unchanged-host-config") {
				t.Fatal("changed caller Git configuration")
			}
		})
	}
}
