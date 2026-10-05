// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDHPrivateLoginPreservesDSXCredentials(t *testing.T) {
	start := strings.Index(seedLaunchLayerDHCredentialsScript, "# Validate the private VMaaS credential")
	if start < 0 {
		t.Fatal("private registry login block missing")
	}
	end := strings.Index(seedLaunchLayerDHCredentialsScript[start:], "helm repo add") + start
	if end < start {
		t.Fatal("private registry login block missing")
	}
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[fail], func(t *testing.T) {
			dir := t.TempDir()
			original := filepath.Join(dir, "dsx-auth")
			if err := os.Mkdir(original, 0700); err != nil {
				t.Fatal(err)
			}
			config := filepath.Join(original, "config.json")
			if err := os.WriteFile(config, []byte("existing DSX credentials"), 0600); err != nil {
				t.Fatal(err)
			}
			stub := `#!/bin/sh
set -eu
test "$1 $2 $3 $4 $5" = 'login nvcr.io -u $oauthtoken --password-stdin'
test "$(cat)" = 'private-vmaas-fixture'
printf '%s' "$DOCKER_CONFIG" > "$AUTH_RECORD"
printf 'private login' > "$DOCKER_CONFIG/config.json"
test "$AUTH_FAIL" = false
`
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(stub), 0700); err != nil {
				t.Fatal(err)
			}
			record := filepath.Join(dir, "auth-record")
			cmd := exec.Command("bash", "-euo", "pipefail", "-c", seedLaunchLayerDHCredentialsScript[start:end])
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "DOCKER_CONFIG="+original, "DANTE_NGC_LAUNCHLAYER_API_KEY=private-vmaas-fixture", "AUTH_RECORD="+record, "AUTH_FAIL="+map[bool]string{false: "false", true: "true"}[fail])
			out, err := cmd.CombinedOutput()
			if (err != nil) != fail {
				t.Fatalf("failure=%v: %v: %s", fail, err, out)
			}
			if strings.Contains(string(out), "private-vmaas-fixture") {
				t.Fatal("private credential leaked")
			}
			preserved, err := os.ReadFile(config)
			if err != nil || string(preserved) != "existing DSX credentials" {
				t.Fatalf("caller credential changed: %v", err)
			}
			used, err := os.ReadFile(record)
			if err != nil || string(used) == original {
				t.Fatalf("private login was not isolated: %v", err)
			}
			if _, err := os.Stat(string(used)); !os.IsNotExist(err) {
				t.Fatalf("temporary credentials were not removed: %v", err)
			}
		})
	}
}
