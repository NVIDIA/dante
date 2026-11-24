// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package pinned

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, script string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{"-c", With("set -euo pipefail\n" + script), "pinned"}, args...)...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func TestFetchChecksTheSHA256AndKeepsACheckedCache(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "tool")
	if err := os.WriteFile(src, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(dir, "cache")
	want := filepath.Join(cache, "tool-"+sum([]byte("v1"))[:16])
	out, err := run(t, `pinned_fetch "$1" tool "file://$2" "$3"`, cache, src, sum([]byte("v1")))
	if err != nil || out != want {
		t.Fatalf("fetch = %q, %v", out, err)
	}
	// The cached copy is used while it matches, even when the source changes.
	if err := os.WriteFile(src, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, `pinned_fetch "$1" tool "file://$2" "$3"`, cache, src, sum([]byte("v1"))); err != nil || out != want {
		t.Fatalf("cached fetch = %q, %v", out, err)
	}
	// A corrupt cache is fetched again; a download that does not match fails and leaves nothing behind.
	if err := os.WriteFile(want, []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = run(t, `pinned_fetch "$1" tool "file://$2" "$3"`, cache, src, sum([]byte("v1")))
	if err == nil || !strings.Contains(out, "does not match its sha256") {
		t.Fatalf("mismatch = %q, %v", out, err)
	}
	if entries, _ := os.ReadDir(cache); len(entries) != 0 {
		t.Fatalf("cache keeps %d files after a mismatch", len(entries))
	}
	if out, err := run(t, `pinned_fetch "$1" tool "file://$2/missing" "$3"`, cache, dir, sum([]byte("v1"))); err == nil || !strings.Contains(out, "cannot download tool") {
		t.Fatalf("missing source = %q, %v", out, err)
	}
}

func TestMemberTakesOneRegularFileFromATar(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "a.tar")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	w := tar.NewWriter(f)
	for name, body := range map[string]string{"./linux-arm64/helm": "helm", "README.md": "doc"} {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.WriteHeader(&tar.Header{Name: "link", Linkname: "README.md", Typeflag: tar.TypeSymlink}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "helm")
	if out, err := run(t, `pinned_member "$1" linux-arm64/helm "$2"`, archive, dest); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	info, err := os.Stat(dest)
	data, _ := os.ReadFile(dest)
	if err != nil || info.Mode().Perm() != 0o755 || string(data) != "helm" {
		t.Fatalf("dest = %q, %v, %v", data, info, err)
	}
	for _, member := range []string{"linux-arm64/kubectl", "link"} {
		if out, err := run(t, `pinned_member "$1" "$2" "$3"`, archive, member, filepath.Join(dir, "x")); err == nil {
			t.Errorf("%s: extracted (%s)", member, out)
		}
	}
}

// An https URL goes through curl: the stub serves a local file, and the
// helper checks it and keeps it in the cache like a file:// download.
func TestFetchDownloadsWithCurl(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	served := filepath.Join(dir, "served")
	if err := os.WriteFile(served, []byte("tool"), 0o644); err != nil {
		t.Fatal(err)
	}
	// curl -fsSL --retry 3 -o OUT URL: count the calls and copy the served file.
	stub := "#!/usr/bin/env bash\necho x >>" + dir + "/calls\nwhile [ $# -gt 2 ]; do [ \"$1\" = -o ] && out=$2; shift; done\ncp " + served + " \"$out\"\n"
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(dir, "cache")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for i := 0; i < 2; i++ {
		if out, err := run(t, `pinned_fetch "$1" tool https://downloads.example.com/tool "$2"`, cache, sum([]byte("tool"))); err != nil || !strings.HasPrefix(out, cache) {
			t.Fatalf("fetch %d: %q %v", i, out, err)
		}
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	if strings.Count(string(calls), "x") != 1 {
		t.Fatalf("curl ran %d times; the second fetch must use the cache", strings.Count(string(calls), "x"))
	}
	if out, err := run(t, `pinned_fetch "$1" other https://downloads.example.com/other "$2"`, cache, sum([]byte("not this"))); err == nil || !strings.Contains(out, "does not match") {
		t.Fatalf("mismatch: %q %v", out, err)
	}
}
