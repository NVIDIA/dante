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

func TestPXEBuilderUsesDerivedRecipeOnBothNativeArchitectures(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("Python is required for the PXE recipe adapter")
	}
	for _, architecture := range []string{"amd64", "arm64"} {
		t.Run(architecture, func(t *testing.T) {
			root := t.TempDir()
			original := "FROM ubuntu:24.04\nRUN set -eu; \\\n\tln -sf /usr/bin/ld.lld /usr/x86_64-linux-gnu/bin/ld.lld; \\\n\ttrue\n"
			source := filepath.Join(root, "dev/docker/Dockerfile.pxe-build-container")
			if err := os.MkdirAll(filepath.Dir(source), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(source, []byte(original), 0644); err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(root, "bin")
			if err := os.Mkdir(bin, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >>\"$PXE_TEST_LOG\"\n"), 0755); err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(root, "docker-arguments")
			script := renderPXEBuildCommands(BuildImagesRequest{Target: "images-all", Registry: "127.0.0.1:5000/dsx-build", Tag: "test"}, architecture)
			command := exec.Command("bash", "-eu", "-c", script)
			command.Env = append(os.Environ(), "root="+root, "builder_name=test", "PXE_TEST_LOG="+log, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("rendered PXE script failed: %v\n%s", err, output)
			}
			generated := filepath.Join(root, "target/dante-pxe/Dockerfile.pxe-build-container")
			body, err := os.ReadFile(generated)
			if err != nil || !strings.Contains(string(body), "mkdir -p /usr/x86_64-linux-gnu/bin") {
				t.Fatalf("missing linker-directory preparation: %v\n%s", err, body)
			}
			args, err := os.ReadFile(log)
			if err != nil || !strings.Contains(string(args), "--file\n"+generated+"\n") || !strings.Contains(string(args), "linux/"+architecture+"\n") {
				t.Fatalf("builder did not select its derived native recipe: %v\n%s", err, args)
			}
			unchanged, err := os.ReadFile(source)
			if err != nil || string(unchanged) != original {
				t.Fatalf("pinned source recipe changed: %v", err)
			}
		})
	}
}
