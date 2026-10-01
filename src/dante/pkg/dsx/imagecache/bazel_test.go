// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagecache

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBazelPublicRegistryAuthIsolatedAndCleaned(t *testing.T) {
	for _, status := range []int{0, 7} {
		t.Run(fmt.Sprintf("exit%d", status), func(t *testing.T) {
			dir := t.TempDir()
			original := filepath.Join(dir, "original")
			if err := os.Mkdir(original, 0700); err != nil {
				t.Fatal(err)
			}
			config := []byte(`{"auths":{"nvcr.io":{"auth":"fixture-secret"},"private.example":{"auth":"other-secret"}},"credsStore":"fixture-helper"}`)
			if err := os.WriteFile(filepath.Join(original, "config.json"), config, 0600); err != nil {
				t.Fatal(err)
			}
			script := BazelPublicRegistryShellHelper() + `
dante_bazel_with_public_registry_auth bash -c '
  [ "$DOCKER_CONFIG" != "$ORIGINAL_CONFIG" ] || exit 90
  [ "$(cat "$DOCKER_CONFIG/config.json")" = "{}" ] || exit 91
  printf "%s" "$DOCKER_CONFIG" > "$TEST_DIR/path"
  ls -ld "$DOCKER_CONFIG" > "$TEST_DIR/mode"
  exit "$TEST_STATUS"
'
status=$?
[ "$DOCKER_CONFIG" = "$ORIGINAL_CONFIG" ] || exit 92
exit "$status"
`
			command := exec.Command("bash", "-c", script)
			command.Env = append(os.Environ(), "DOCKER_CONFIG="+original, "ORIGINAL_CONFIG="+original, "TEST_DIR="+dir, fmt.Sprintf("TEST_STATUS=%d", status))
			output, err := command.CombinedOutput()
			actualStatus := 0
			if exit, ok := err.(*exec.ExitError); ok {
				actualStatus = exit.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if actualStatus != status {
				t.Fatalf("exit=%d, expected=%d: %s", actualStatus, status, output)
			}
			if strings.Contains(string(output), "secret") {
				t.Fatal("registry credentials were printed")
			}
			untouched, err := os.ReadFile(filepath.Join(original, "config.json"))
			if err != nil || string(untouched) != string(config) {
				t.Fatalf("host configuration changed: %v", err)
			}
			temporary, err := os.ReadFile(filepath.Join(dir, "path"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(string(temporary)); !os.IsNotExist(err) {
				t.Fatalf("temporary configuration remains: %v", err)
			}
			mode, err := os.ReadFile(filepath.Join(dir, "mode"))
			if err != nil || !strings.HasPrefix(string(mode), "drwx------") {
				t.Fatalf("temporary configuration was not private: %v", err)
			}
		})
	}
}
