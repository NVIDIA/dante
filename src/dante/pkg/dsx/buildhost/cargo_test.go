// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package buildhost

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCargoSetupInstallsAdapterAndPreservesArguments(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 required")
	}
	directory := t.TempDir()
	bin := filepath.Join(directory, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"flock": "#!/bin/sh\nexit 0\n", "docker": "#!/bin/sh\nprintf '<%s>\\n' \"$@\"\n"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(directory, "cargo ' cache")
	cold := true
	script := "set -eu\n" + CargoSetup(Config{Root: root, Cold: &cold}) + "docker build -\ndocker run 'two words'\n"
	cmd := exec.Command("bash", "-c", script)
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "DANTE_CARGO_") && !strings.HasPrefix(e, "DANTE_BUILD_") && !strings.HasPrefix(e, "PATH=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "PATH="+bin+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("setup: %v\n%s", err, out)
	}
	for _, want := range []string{"<build>\n<--no-cache>\n<->", "<run>\n<two words>"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("missing %q in %s", want, out)
		}
	}
	for _, name := range []string{"registry", "git"} {
		if info, err := os.Stat(filepath.Join(root, name)); err != nil || !info.IsDir() {
			t.Fatalf("cache %s: %v", name, err)
		}
	}
}

func TestColdCacheRequiresExplicitRoot(t *testing.T) {
	cold := true
	cmd := exec.Command("bash", "-c", CargoSetup(Config{Cold: &cold}))
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "requires an explicit fresh") {
		t.Fatalf("expected configuration failure: %v %s", err, out)
	}
}
