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

func TestPrepareLabCheckoutPreservesPublicSourceAndPrivateConfigModes(t *testing.T) {
	root := t.TempDir()
	source, dependency := filepath.Join(root, "source"), filepath.Join(root, "dependency")
	runGit := func(directory string, args ...string) {
		t.Helper()
		command := exec.Command("git", append([]string{"-C", directory}, args...)...)
		command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("fixture git %v: %v\n%s", args, err, output)
		}
	}
	for _, directory := range []string{source, dependency} {
		if err := os.MkdirAll(filepath.Join(directory, "pxe/mkosi.skeleton/usr"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, "pxe/mkosi.skeleton/usr/fixture"), []byte("public source"), 0644); err != nil {
			t.Fatal(err)
		}
		runGit(directory, "init", "--quiet")
		runGit(directory, "add", ".")
		runGit(directory, "-c", "user.name=Test Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--quiet", "-m", "fixture")
	}
	runGit(source, "-c", "protocol.file.allow=always", "submodule", "add", "--quiet", dependency, "pxe/mkosi")
	runGit(source, "-c", "user.name=Test Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--quiet", "-am", "submodule fixture")
	outputPath := filepath.Join(root, "lab")
	script, err := BuildPrepareLabConfigScript(LabConfigRequest{}, source, outputPath, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0755); err != nil {
		t.Fatal(err)
	}
	// Execute the actual generated checkout and submodule commands. Stub only
	// the independent YAML patcher, which writes a private configuration here.
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte("#!/bin/sh\ncat >/dev/null\nprintf private >\"$2/private-config\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("bash", "-c", "set -euo pipefail\numask 077\n"+script)
	command.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "GIT_ALLOW_PROTOCOL=file", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("prepare with private umask: %v\n%s", err, output)
	}
	for _, relative := range []string{"pxe/mkosi.skeleton/usr", "pxe/mkosi/pxe/mkosi.skeleton/usr"} {
		for _, path := range []string{filepath.Join(outputPath, relative), filepath.Join(outputPath, relative, "fixture")} {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			want := os.FileMode(0755)
			if strings.HasSuffix(path, "/fixture") {
				want = 0644
			}
			if info.Mode().Perm() != want {
				t.Errorf("%s mode %04o, want %04o", path, info.Mode().Perm(), want)
			}
		}
	}
	info, err := os.Stat(filepath.Join(outputPath, "private-config"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("configuration no longer private: %v %v", info, err)
	}
}
