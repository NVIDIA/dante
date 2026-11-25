// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStageDPFArchiveWithPrivateCallerUmask(t *testing.T) {
	payload, _, err := DPFArchive()
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	target := filepath.Join(directory, "snapshot")
	secret := filepath.Join(directory, "caller-private")
	stage := func() ([]byte, error) {
		cmd := exec.Command("bash", "-c", "set -eu; umask 077; "+StageArchiveCommand(target)+"; printf private >"+quote(secret))
		cmd.Stdin = bytes.NewReader(payload)
		return cmd.CombinedOutput()
	}
	for attempt := range 2 {
		if output, err := stage(); err != nil {
			t.Fatalf("stage attempt %d: %v\n%s", attempt, err, output)
		}
	}
	if err := filepath.WalkDir(target, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		minimum := os.FileMode(0444)
		if entry.IsDir() {
			minimum = 0555
		}
		if info.Mode().Perm()&minimum != minimum {
			t.Errorf("public source %s is inaccessible: %04o", path, info.Mode().Perm())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(secret)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("caller private file permissions changed: %v %v", info, err)
	}
	// A failed permission scan is not proof that a cached snapshot is usable.
	bin := filepath.Join(directory, "bin")
	if err := os.Mkdir(bin, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "find"), []byte("#!/bin/sh\nexit 19\n"), 0755); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("bash", "-c", StageArchiveCommand(target))
	command.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	command.Stdin = bytes.NewReader(payload)
	if output, err := command.CombinedOutput(); err == nil {
		t.Fatalf("failed permission scan accepted: %s", output)
	}
	// Previously completed snapshots can retain the original bad modes. Never
	// accept them as cache hits or silently chmod source in use by another run.
	if err := os.Chmod(filepath.Join(target, "library"), 0700); err != nil {
		t.Fatal(err)
	}
	output, err := stage()
	if err == nil || !strings.Contains(string(output), "restrictive permissions") {
		t.Fatalf("bad completed snapshot accepted: %v\n%s", err, output)
	}
}

func TestPXECacheIncludesPublicSourcePermissions(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is required for PXE cache tests")
	}
	command := exec.Command("python3", "dpf_test_assets/pxe_permissions_test.py", "assets/adapter/pxe-input-digest.py")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("PXE permission cache tests: %v\n%s", err, output)
	}
}
