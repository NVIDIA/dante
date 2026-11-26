// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestStratumBuilderCacheHitRequiresNoSource(t *testing.T) {
	for _, platform := range []string{"linux/arm64", "linux/amd64"} {
		calls := 0
		image, err := prepareStratumBuilder(func(dir, command string, args ...string) (string, error) {
			calls++
			if command != "bash" || len(args) != 2 || !strings.Contains(args[1], "dante_pull_cached_image") || !strings.Contains(args[1], platform) {
				t.Fatalf("cache hit performed a source operation: %s %v", command, args)
			}
			return "", nil
		}, StratumBuilderRequest{Revision: strings.Repeat("a", 40), Platform: platform, ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team"}})
		if err != nil || calls != 1 || !strings.HasSuffix(image, ":aaaaaaaaaaaa-"+strings.TrimPrefix(platform, "linux/")) {
			t.Fatalf("wrong native compiler cache: %s %v", image, err)
		}
	}
}

func TestStratumBuilderUsesPinnedSourceAndExplicitPlatform(t *testing.T) {
	var events []string
	runner := fakeRunner(&events, "")
	build := ""
	image, err := prepareStratumBuilder(func(dir, command string, args ...string) (string, error) {
		if command == "docker" && args[0] == "build" {
			build = strings.Join(args, " ")
		}
		return runner(dir, command, args...)
	}, StratumBuilderRequest{SourcePath: t.TempDir(), Revision: strings.Repeat("a", 40), Platform: "linux/arm64"})
	if err != nil || image != "stratumsim-rust-builder:aaaaaaaaaaaa" {
		t.Fatalf("build: %s %v", image, err)
	}
	if !strings.Contains(build, "--platform linux/arm64") || !strings.Contains(build, "STRATUMSIM_BUILDER_REVISION="+strings.Repeat("a", 40)) {
		t.Fatalf("missing native platform/source provenance: %s", build)
	}
}

func TestStratumRejectsInvalidAgentSocket(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "/nonexistent/dante-test-agent")
	if _, err := stratumSSHAgentArguments(nil); err == nil {
		t.Fatal("invalid agent socket accepted")
	}
}

func TestStratumBuilderRealRunnerRejectsDirtySource(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "standard"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	bin := t.TempDir()
	revision := strings.Repeat("a", 40)
	script := "#!/bin/sh\ncase \"$1\" in\nrev-parse) printf '%s\\n' " + revision + ";;\nstatus) printf ' M Cargo.lock\\n';;\n*) exit 91;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err := prepareStratumBuilder(run, StratumBuilderRequest{SourcePath: t.TempDir(), Revision: revision, Platform: "linux/arm64"})
	if err == nil || !strings.Contains(err.Error(), "unmodified source checkout") {
		t.Fatalf("dirty source must be rejected before any Docker build: %v", err)
	}
}
