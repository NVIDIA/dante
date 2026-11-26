// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package godevice

import (
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestCompilerCommandUsesArgvWithoutShellExpansion(t *testing.T) {
	got, err := compilerCommand(`"/tools with spaces/cc" -DNAME='a b' '$(unsafe)'`)
	want := []string{"/tools with spaces/cc", "-DNAME=a b", "$(unsafe)"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, invalid := range []string{"", `"unfinished`, `''`} {
		if _, err := compilerCommand(invalid); err == nil {
			t.Fatalf("accepted %q", invalid)
		}
	}
}

func TestCompilerPathUsesRequestEnvironment(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "request-compiler")
	if err := os.WriteFile(path, []byte("compiler"), 0700); err != nil {
		t.Fatal(err)
	}
	got, err := compilerPath("request-compiler", t.TempDir(), []string{"PATH=/wrong", "PATH=" + directory})
	if err != nil || got != path {
		t.Fatalf("resolved %q: %v", got, err)
	}
	if _, err := compilerPath("request-compiler", directory, []string{"PATH=."}); err == nil {
		t.Fatal("implicit relative compiler accepted")
	}
}

func TestToolchainIdentityUsesCompilerAndLibcBytes(t *testing.T) {
	directory := t.TempDir()
	write := func(name, data string, mode os.FileMode) string {
		t.Helper()
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("compile", "go compiler one", 0600)
	write("link", "go linker one", 0600)
	libc := write("libc.so.6", "libc one", 0600)
	script := "#!/bin/sh\ncase \"$1\" in\n--version) echo 'compiler 1.0';;\n-print-file-name=libc.so.6) echo '" + libc + "';;\n*) exit 2;;\nesac\n"
	compiler := write("cc with spaces", script, 0700)
	settings := func(policy string) map[string]string {
		t.Helper()
		result := map[string]string{"GOTOOLDIR": directory, "GOTOOLCHAIN": policy, "GOVERSION": "go1.26.7", "CC": `"` + compiler + `"`, "CXX": `"` + compiler + `"`}
		if err := identifyToolchain(t.Context(), goCommand{}, directory, result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := settings("auto")
	for _, policy := range []string{"local", "go1.26.7"} {
		if !maps.Equal(first, settings(policy)) {
			t.Fatalf("selection policy %q changed the same effective toolchain identity", policy)
		}
	}
	if first["vmctl:host"] != runtime.GOOS+"/"+runtime.GOARCH || first["GOTOOLDIR"] != "" {
		t.Fatal("host identity or path normalization failed")
	}
	write("compile", "go compiler patched", 0600)
	second := settings("local")
	if first["vmctl:go-compile"] == second["vmctl:go-compile"] {
		t.Fatal("Go compiler replacement reused identity")
	}
	write("cc with spaces", script+"# distro patch\n", 0700)
	third := settings("local")
	if second["vmctl:CC:executable"] == third["vmctl:CC:executable"] {
		t.Fatal("same-version C compiler replacement reused identity")
	}
	if runtime.GOOS == "linux" {
		write("libc.so.6", "libc patched", 0600)
		fourth := settings("local")
		if third["vmctl:glibc"] == fourth["vmctl:glibc"] {
			t.Fatal("glibc replacement reused identity")
		}
	}
	if err := os.Remove(compiler); err != nil {
		t.Fatal(err)
	}
	broken := map[string]string{"GOTOOLDIR": directory, "CC": compiler, "CXX": compiler}
	if err := identifyToolchain(t.Context(), goCommand{}, directory, broken); err == nil {
		t.Fatal("unavailable compiler silently omitted")
	}
}
