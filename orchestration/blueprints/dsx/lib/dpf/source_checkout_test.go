// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dpf

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func sourceGuardGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	flags := []string{"-C", root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}
	command := exec.Command("git", append(flags, args...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return string(output)
}

func TestBuildSourceCheckoutAllowsOnlyNativeBuildDirectories(t *testing.T) {
	for _, scenario := range []struct {
		name, output, kind string
		tracked, staged    bool
		wrongRevision      bool
		wantError          string
	}{
		{name: "clean"},
		{name: "retained ARM64 output", output: "target-arm64-local"},
		{name: "retained AMD64 output", output: "target-amd64-local"},
		{name: "tracked source edit with cache", output: "target-arm64-local", tracked: true, wantError: "clean source checkout"},
		{name: "staged source edit with cache", output: "target-amd64-local", tracked: true, staged: true, wantError: "clean source checkout"},
		{name: "tracked output edit", output: "target-arm64-local", kind: "tracked-output", wantError: "clean source checkout"},
		{name: "unrelated untracked file", output: "notes.txt", kind: "file", wantError: "clean source checkout"},
		{name: "similarly named directory", output: "target-arm64-local-backup", wantError: "clean source checkout"},
		{name: "ARM64 output is a file", output: "target-arm64-local", kind: "file", wantError: "not a file or symlink"},
		{name: "AMD64 output is a symlink", output: "target-amd64-local", kind: "symlink", wantError: "not a file or symlink"},
		{name: "ARM64 output is a dangling symlink", output: "target-arm64-local", kind: "dangling-symlink", wantError: "not a file or symlink"},
		{name: "wrong pinned revision with cache", output: "target-arm64-local", wrongRevision: true, wantError: "revision mismatch"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root := t.TempDir()
			sourceGuardGit(t, root, "init", "-q")
			write := func(name, content string) {
				t.Helper()
				file := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(content), 0644); err != nil {
					t.Fatal(err)
				}
			}
			write("source.rs", "original\n")
			if scenario.kind == "tracked-output" {
				write(scenario.output+"/tracked.rs", "original\n")
			}
			sourceGuardGit(t, root, "add", ".")
			sourceGuardGit(t, root, "commit", "-qm", "fixture")
			revision := strings.TrimSpace(sourceGuardGit(t, root, "rev-parse", "HEAD"))
			if scenario.wrongRevision {
				revision = strings.Repeat("0", 40)
			}
			if scenario.output != "" {
				switch scenario.kind {
				case "file":
					write(scenario.output, "operator data\n")
				case "symlink", "dangling-symlink":
					target := t.TempDir()
					if scenario.kind == "dangling-symlink" {
						target = filepath.Join(target, "missing")
					}
					if err := os.Symlink(target, filepath.Join(root, scenario.output)); err != nil {
						t.Fatal(err)
					}
				case "tracked-output":
					write(scenario.output+"/tracked.rs", "user edit\n")
				default:
					write(scenario.output+"/release/artifact", "retained build cache\n")
				}
			}
			if scenario.tracked {
				write("source.rs", "user edit\n")
				if scenario.staged {
					sourceGuardGit(t, root, "add", "source.rs")
				}
			}
			before := sourceGuardGit(t, root, "status", "--porcelain", "--untracked-files=all")
			beforeDiff := sourceGuardGit(t, root, "diff", "HEAD", "--binary")
			command := exec.Command("bash", "-c", "set -euo pipefail\nroot="+shellQuote(root)+"\n"+sourceCheckoutValidation(revision))
			command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
			output, err := command.CombinedOutput()
			if (err != nil) != (scenario.wantError != "") || !strings.Contains(string(output), scenario.wantError) {
				t.Fatalf("guard error=%v, expected %q\n%s", err, scenario.wantError, output)
			}
			if after := sourceGuardGit(t, root, "status", "--porcelain", "--untracked-files=all"); before != after {
				t.Fatal("validation changed the checkout status")
			}
			if after := sourceGuardGit(t, root, "diff", "HEAD", "--binary"); beforeDiff != after {
				t.Fatal("validation changed source contents")
			}
			if scenario.kind == "" && scenario.output != "" {
				data, err := os.ReadFile(filepath.Join(root, scenario.output, "release/artifact"))
				if err != nil || string(data) != "retained build cache\n" {
					t.Fatalf("validation changed the retained cache: %v", err)
				}
			}
		})
	}
}
