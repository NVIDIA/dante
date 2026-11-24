// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"archive/tar"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The InfraSim builder's Dockerfile reads the source archive as its own user, and the bring-up runs under umask 077.
// The archive build_stratumsim makes from an owner-only tree must still be readable by everyone ("Permission denied"
// on .bazelrc in the builder otherwise).
func TestStratumSimSourceArchiveIsWorldReadable(t *testing.T) {
	requireTools(t, "bash", "tar")
	content, err := assets.ReadFile("assets/dsx-site.sh")
	if err != nil {
		t.Fatal(err)
	}
	var line string
	for _, l := range strings.Split(string(content), "\n") {
		if strings.Contains(l, `tar -cf "$source/rust-builder-publish/source.tar"`) {
			line = strings.TrimSpace(l)
		}
	}
	if line == "" {
		t.Fatal("build_stratumsim has no source archive step")
	}
	if !strings.Contains(string(content), "    umask 022\n    cd \"$source\"\n    git init -q .") {
		t.Error("the InfraSim checkout does not run under umask 022")
	}
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, ".bazelrc"), []byte("build --config=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(source, "crates"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(source, "rust-builder-publish"), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", "set -e; umask 077; "+line, "bash")
	cmd.Env = append(os.Environ(), "source="+source)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	f, err := os.Open(filepath.Join(source, "rust-builder-publish", "source.tar"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := tar.NewReader(f)
	seen := 0
	for {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		seen++
		if h.Mode&0o004 == 0 || (h.Typeflag == tar.TypeDir && h.Mode&0o001 == 0) {
			t.Errorf("%s has mode %o: not readable by the builder user", h.Name, h.Mode)
		}
	}
	if seen < 3 {
		t.Fatalf("archive has %d entries", seen)
	}
}
