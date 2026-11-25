// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateOutputTightensExistingFilesAndDoesNotFollowFileSymlinks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "report")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "report.json")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := WritePrivateFile(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct {
		path string
		mode os.FileMode
	}{{dir, 0700}, {path, 0600}} {
		s, err := os.Stat(v.path)
		if err != nil || s.Mode().Perm() != v.mode {
			t.Fatalf("incorrect permissions %s: %v", v.path, err)
		}
	}
	outside := filepath.Join(t.TempDir(), "untouched")
	os.WriteFile(outside, []byte("outside"), 0600)
	os.Remove(path)
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	if err := WritePrivateFile(path, []byte("inside")); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(outside)
	if err != nil || string(b) != "outside" {
		t.Fatal("followed destination symlink")
	}
	link := filepath.Join(t.TempDir(), "linked-dir")
	os.Symlink(dir, link)
	if err := WritePrivateFile(filepath.Join(link, "unsafe"), nil); err == nil {
		t.Fatal("followed directory symlink")
	}
}
