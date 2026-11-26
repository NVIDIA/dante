// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func outputGuardGit(t *testing.T, directory string, args ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", directory, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "-c", "protocol.file.allow=always"}, args...)...)
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestSourceCheckoutVerifiesOfficialGeneratedOutputs(t *testing.T) {
	for _, tc := range []struct {
		name, variant string
		change        func(*testing.T, string, string)
		wantError     bool
	}{
		{name: "exact official outputs"},
		{name: "older mkosi config location", variant: "10-debian-ubuntu"},
		{name: "tracked source edit", wantError: true, change: func(t *testing.T, root, _ string) {
			writeTestFile(t, filepath.Join(root, "source.rs"), "user changes\n", 0644)
		}},
		{name: "staged source edit", wantError: true, change: func(t *testing.T, root, _ string) {
			writeTestFile(t, filepath.Join(root, "source.rs"), "user changes\n", 0644)
			outputGuardGit(t, root, "add", "source.rs")
		}},
		{name: "unrelated untracked file", wantError: true, change: func(t *testing.T, root, _ string) {
			writeTestFile(t, filepath.Join(root, "notes.txt"), "user notes\n", 0644)
		}},
		{name: "additional mkosi edit", wantError: true, change: func(t *testing.T, root, config string) {
			writeTestFile(t, filepath.Join(root, "pxe/mkosi", config), "Packages=\n        user-added-package\n", 0644)
		}},
		{name: "other mkosi file", wantError: true, change: func(t *testing.T, root, _ string) {
			writeTestFile(t, filepath.Join(root, "pxe/mkosi/other.py"), "user changes\n", 0644)
		}},
		{name: "untracked mkosi file", wantError: true, change: func(t *testing.T, root, _ string) {
			writeTestFile(t, filepath.Join(root, "pxe/mkosi/notes.txt"), "user notes\n", 0644)
		}},
		{name: "staged mkosi patch", wantError: true, change: func(t *testing.T, root, config string) {
			outputGuardGit(t, filepath.Join(root, "pxe/mkosi"), "add", config)
		}},
		{name: "changed mkosi HEAD", wantError: true, change: func(t *testing.T, root, _ string) {
			outputGuardGit(t, filepath.Join(root, "pxe/mkosi"), "commit", "-am", "user commit")
		}},
		{name: "staged submodule HEAD", wantError: true, change: func(t *testing.T, root, _ string) {
			outputGuardGit(t, filepath.Join(root, "pxe/mkosi"), "commit", "-am", "user commit")
			outputGuardGit(t, root, "add", "pxe/mkosi")
		}},
		{name: "mkosi file mode", wantError: true, change: func(t *testing.T, root, config string) {
			if err := os.Chmod(filepath.Join(root, "pxe/mkosi", config), 0755); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "mkosi config symlink", wantError: true, change: func(t *testing.T, root, config string) {
			name := filepath.Join(root, "pxe/mkosi", config)
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			outside := filepath.Join(t.TempDir(), "config")
			writeTestFile(t, outside, string(data), 0644)
			if err := os.Remove(name); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, name); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "modified generated helper", wantError: true, change: func(t *testing.T, root, _ string) {
			writeTestFile(t, filepath.Join(root, "pxe/mkosi.profiles/scout-loader-x86_64/mkosi.extra/opt/forge/forge-scout-network.sh"), "user changes\n", 0644)
		}},
		{name: "extra generated-directory file", wantError: true, change: func(t *testing.T, root, _ string) {
			writeTestFile(t, filepath.Join(root, "pxe/mkosi.profiles/scout-loader-aarch64/mkosi.extra/opt/user-file"), "user changes\n", 0644)
		}},
		{name: "generated helper symlink", wantError: true, change: func(t *testing.T, root, _ string) {
			name := filepath.Join(root, "pxe/mkosi.profiles/scout-loader-x86_64/mkosi.extra/opt/forge/forge-scout-network.sh")
			if err := os.Remove(name); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, "pxe/common_files/forge-scout-network.sh"), name); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "runner symlink", wantError: true, change: func(t *testing.T, root, _ string) {
			name := filepath.Join(root, "crates/machine-validation/images/machine-validation-runner.tar")
			if err := os.Remove(name); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, "source.rs"), name); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			variant := tc.variant
			if variant == "" {
				variant = "10-debian-kali-ubuntu"
			}
			config := "mkosi/resources/mkosi-tools/mkosi.conf.d/" + variant + "/mkosi.conf"
			origin := t.TempDir()
			outputGuardGit(t, origin, "init", "-q")
			if err := os.MkdirAll(filepath.Dir(filepath.Join(origin, config)), 0755); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(origin, config), "Packages=\n        xz-utils\n        zypper\n", 0644)
			writeTestFile(t, filepath.Join(origin, "other.py"), "original\n", 0644)
			outputGuardGit(t, origin, "add", ".")
			outputGuardGit(t, origin, "commit", "-qm", "pinned mkosi")

			root := t.TempDir()
			outputGuardGit(t, root, "init", "-q")
			outputGuardGit(t, root, "submodule", "add", "-q", origin, "pxe/mkosi")
			if err := os.MkdirAll(filepath.Join(root, "pxe/common_files"), 0755); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(root, "Makefile"), "images-machine-validation:\n\tdocker save --output crates/machine-validation/images/machine-validation-runner.tar machine-validation-runner:$(IMAGE_TAG)\n", 0644)
			writeTestFile(t, filepath.Join(root, "pxe/Makefile.toml"), "[tasks.mkosi-remove-zypper-from-debian-tools]\nscript = '''\nsed -i '/zypper/d' ${REPO_ROOT}/pxe/mkosi/"+config+"\n'''\n", 0644)
			writeTestFile(t, filepath.Join(root, "pxe/common_files/forge-scout-network.sh"), "#!/bin/sh\necho original\n", 0644)
			writeTestFile(t, filepath.Join(root, "source.rs"), "original\n", 0644)
			// The real checkout already tracks files beneath these directories.
			for _, name := range []string{"crates/machine-validation/images", "pxe/mkosi.profiles/scout-loader-aarch64/mkosi.extra", "pxe/mkosi.profiles/scout-loader-x86_64/mkosi.extra"} {
				if err := os.MkdirAll(filepath.Join(root, name), 0755); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(root, name, ".keep"), "", 0644)
			}
			outputGuardGit(t, root, "add", ".")
			outputGuardGit(t, root, "commit", "-qm", "pinned nico")

			writeTestFile(t, filepath.Join(root, "pxe/mkosi", config), "Packages=\n        xz-utils\n", 0644)
			writeTestFile(t, filepath.Join(root, "crates/machine-validation/images/machine-validation-runner.tar"), "generated image archive\n", 0644)
			for _, arch := range []string{"aarch64", "x86_64"} {
				dir := filepath.Join(root, "pxe/mkosi.profiles/scout-loader-"+arch+"/mkosi.extra/opt/forge")
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
				writeTestFile(t, filepath.Join(dir, "forge-scout-network.sh"), "#!/bin/sh\necho original\n", 0644)
			}
			if tc.change != nil {
				tc.change(t, root, config)
			}
			before := outputGuardGit(t, root, "status", "--porcelain")
			beforeDiff := outputGuardGit(t, root, "diff", "--binary") + outputGuardGit(t, filepath.Join(root, "pxe/mkosi"), "diff", "--binary")
			command := exec.Command("bash", "-c", "set -euo pipefail\ncreated=false\nsource_path="+shellQuote(root)+"\n"+validateSourceCheckoutScript)
			out, err := command.CombinedOutput()
			if (err != nil) != tc.wantError {
				t.Fatalf("guard error=%v, want error=%v\nstatus:\n%s\noutput:\n%s", err, tc.wantError, before, out)
			}
			if tc.wantError && !strings.Contains(string(out), "uncommitted changes") {
				t.Fatalf("guard did not reject the actual source status: %s", out)
			}
			after := outputGuardGit(t, root, "status", "--porcelain")
			afterDiff := outputGuardGit(t, root, "diff", "--binary") + outputGuardGit(t, filepath.Join(root, "pxe/mkosi"), "diff", "--binary")
			if before != after || beforeDiff != afterDiff {
				t.Fatal("read-only source guard changed the checkout or submodule")
			}
		})
	}
}

func TestSourceCheckoutGuardOnBuiltSource(t *testing.T) {
	root := os.Getenv("DANTE_NICO_TEST_SOURCE_CHECKOUT")
	if root == "" {
		t.Skip("set DANTE_NICO_TEST_SOURCE_CHECKOUT for read-only verification of an actual upstream build checkout")
	}
	before := outputGuardGit(t, root, "status", "--porcelain")
	command := exec.Command("bash", "-c", "set -euo pipefail\ncreated=false\nsource_path="+shellQuote(root)+"\n"+validateSourceCheckoutScript)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("built source guard: %v\n%s\nstatus:\n%s", err, out, before)
	}
	if after := outputGuardGit(t, root, "status", "--porcelain"); before != after {
		t.Fatal("read-only guard changed the built source checkout")
	}
}
