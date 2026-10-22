// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootCargoSharedCacheMountsLockAndFailureCleanup(t *testing.T) {
	if _, err := exec.LookPath("flock"); err != nil {
		t.Skip("shared Cargo cache verification requires flock")
	}
	for _, family := range []string{"pxe", "bfb"} {
		for _, failure := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/failure=%t", family, failure), func(t *testing.T) {
				dir := t.TempDir()
				cacheRoot := filepath.Join(dir, "shared cargo")
				source := filepath.Join(dir, "source")
				log := filepath.Join(dir, "commands")
				fake := `#!/bin/sh
if flock -n "$DANTE_CARGO_CACHE_ROOT/.runtime.lock" true; then
  echo 'shared Cargo cache is not locked' >&2; exit 98
fi
printf '%s\n' "$@" >>"$TEST_LOG"
for arg in "$@"; do [ "$arg" != chown ] || exit 0; done
[ "$TEST_FAILURE" = false ] || exit 42
`
				for name, contents := range map[string]string{
					"docker": fake,
					// Simulate root-owned downloads, including after a Cargo failure.
					"find": "#!/bin/sh\nprintf 'root-owned-download\\n'\n",
				} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0755); err != nil {
						t.Fatal(err)
					}
				}
				task := "build-boot-artifacts-x86-host-sa"
				cargoTarget := "/cargo"
				if family == "bfb" {
					task = "build-boot-artifacts-bfb-sa"
					cargoTarget = source + "/target/dante-pxe/cargo"
				}
				cmd := exec.Command("sh", "assets/pxe/cargo-wrapper.sh", "make", "--cwd", "pxe", "--env", "SA_ENABLEMENT=1", task)
				cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_LOG="+log,
					fmt.Sprintf("TEST_FAILURE=%t", failure), "DANTE_CARGO_CACHE_ROOT="+cacheRoot,
					"DANTE_NICO_PXE_SOURCE="+source, "DANTE_NICO_PXE_BUILDER=fixture/pxe:tag",
					"DANTE_NICO_BFB_BUILDER=fixture/bfb:tag", "DANTE_NICO_BFB_PLATFORM=linux/arm64", "VERSION=v1.2.3")
				out, err := cmd.CombinedOutput()
				if failure {
					if failed, ok := err.(*exec.ExitError); !ok || failed.ExitCode() != 42 {
						t.Fatalf("Cargo failure was not preserved: %v %s", err, out)
					}
				} else if err != nil {
					t.Fatalf("build failed: %v %s", err, out)
				}
				commands, err := os.ReadFile(log)
				if err != nil {
					t.Fatal(err)
				}
				for _, part := range []string{"registry", "git"} {
					if !strings.Contains(string(commands), cacheRoot+"/"+part+":"+cargoTarget+"/"+part+"\n") {
						t.Fatalf("missing shared %s mount: %s", part, commands)
					}
					if _, err := os.Stat(filepath.Join(cacheRoot, part)); err != nil {
						t.Fatalf("cleanup deleted shared dependency cache: %v", err)
					}
				}
				if !strings.Contains(string(commands), "chown\n-R\n") {
					t.Fatalf("root-owned downloads were not restored: %s", commands)
				}
				if strings.Contains(string(commands), cacheRoot+":") {
					t.Fatal("shared Cargo root must never mount credentials or configuration")
				}
				if err := exec.Command("flock", "-n", filepath.Join(cacheRoot, ".runtime.lock"), "true").Run(); err != nil {
					t.Fatalf("build exit did not release shared cache lock: %v", err)
				}
			})
		}
	}
}

func TestBFBCompilerReceivesHostDependencyMountsOnlyForCargo(t *testing.T) {
	for _, cargo := range []bool{false, true} {
		t.Run(fmt.Sprintf("cargo=%t", cargo), func(t *testing.T) {
			dir := t.TempDir()
			docker := filepath.Join(dir, "docker")
			if err := os.WriteFile(docker, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0755); err != nil {
				t.Fatal(err)
			}
			args := []string{"assets/pxe/bfb-docker-wrapper.sh", "run", "--rm", "--volume", dir + ":/carbide"}
			if cargo {
				args = append(args, "--env", "CARGO_HOME=/cargo", "-v", dir+"/local-cargo:/cargo")
			}
			args = append(args, "build-artifacts-container-cross-aarch64:latest", "cargo", "build")
			cmd := exec.Command("sh", args...)
			cmd.Env = append(os.Environ(), "DANTE_NICO_BFB_DOCKER="+docker, "DANTE_NICO_PXE_SOURCE="+dir,
				"DANTE_CARGO_CACHE_ROOT="+dir+"/shared cargo", "CARGO_HOME="+dir+"/local-cargo")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("nested Docker wrapper failed: %v %s", err, out)
			}
			for _, part := range []string{"registry", "git"} {
				if strings.Contains(string(out), dir+"/shared cargo/"+part+":/cargo/"+part+"\n") != cargo {
					t.Fatalf("wrong cache mounts for cargo=%t: %s", cargo, out)
				}
			}
		})
	}
}
