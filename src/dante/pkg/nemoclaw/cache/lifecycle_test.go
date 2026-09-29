// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cache

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDestroyAndPurgeCache(t *testing.T) {
	for _, purge := range []string{"false", "true"} {
		t.Run(purge, func(t *testing.T) {
			root := t.TempDir()
			checkout := filepath.Join(root, "checkout")
			downloads := filepath.Join(root, "downloads")
			run := func(script string) {
				t.Helper()
				cmd := exec.Command("bash", "-eu", "-c", script)
				cmd.Env = append(os.Environ(), "INSTALL_DIR="+checkout, "TEST_CACHE="+downloads, "PURGE_CACHE="+purge, "REMOVE_INSTALL_DIR=false", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
				if output, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, output)
				}
			}
			run(`git init "$INSTALL_DIR"
git -C "$INSTALL_DIR" config user.email test@example.com
git -C "$INSTALL_DIR" config user.name Test
printf 'source\n' > "$INSTALL_DIR/source"
printf '.env\nnode_modules/\n' > "$INSTALL_DIR/.gitignore"
git -C "$INSTALL_DIR" add .
git -C "$INSTALL_DIR" -c core.hooksPath=/dev/null commit -m fixture
printf 'deployment change' >> "$INSTALL_DIR/source"
printf 'credential' > "$INSTALL_DIR/.env"
mkdir -p "$INSTALL_DIR/node_modules" "$TEST_CACHE/npm/_cacache" "$TEST_CACHE/npm/_logs" "$TEST_CACHE/pip"
printf 'dependency' > "$INSTALL_DIR/node_modules/dependency"
printf 'package' > "$TEST_CACHE/npm/_cacache/package"
printf 'log' > "$TEST_CACHE/npm/_logs/install.log"
printf 'wheel' > "$TEST_CACHE/pip/package.whl"
`)
			run("sudo_cmd() { \"$@\"; }\n" + LifecycleScript + "\nNEMOCLAW_DOWNLOAD_CACHE=$TEST_CACHE\nclean_nemoclaw_checkout\nclean_nemoclaw_download_cache\n")
			for _, p := range []string{filepath.Join(checkout, ".env"), filepath.Join(checkout, "node_modules"), filepath.Join(downloads, "npm/_logs")} {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Fatalf("deployment data retained: %s (%v)", p, err)
				}
			}
			for _, p := range []string{checkout, downloads} {
				_, err := os.Stat(p)
				if purge == "true" && !os.IsNotExist(err) {
					t.Fatalf("purge retained %s", p)
				}
				if purge == "false" && err != nil {
					t.Fatal(err)
				}
			}
			if purge == "false" {
				for p, want := range map[string]string{filepath.Join(checkout, "source"): "source\n", filepath.Join(downloads, "npm/_cacache/package"): "package", filepath.Join(downloads, "pip/package.whl"): "wheel"} {
					got, err := os.ReadFile(p)
					if err != nil || string(got) != want {
						t.Fatalf("cache/source mismatch %s: %v", p, err)
					}
				}
				// Repeated cleanup must be safe and retain the same reusable inputs.
				run("sudo_cmd() { \"$@\"; }\n" + LifecycleScript + "\nNEMOCLAW_DOWNLOAD_CACHE=$TEST_CACHE\nclean_nemoclaw_checkout\nclean_nemoclaw_download_cache\n")
			}
		})
	}
}

func TestUnknownCheckoutFailsClosed(t *testing.T) {
	root := t.TempDir()
	cmd := exec.Command("bash", "-eu", "-c", "sudo_cmd() { \"$@\"; }\n"+LifecycleScript+"\nclean_nemoclaw_checkout")
	cmd.Env = append(os.Environ(), "INSTALL_DIR="+root, "PURGE_CACHE=false", "REMOVE_INSTALL_DIR=false")
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "unrecognized") {
		t.Fatalf("unexpected result %v: %s", err, output)
	}
}
