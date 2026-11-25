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

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func authMode(t *testing.T, mode string) {
	t.Helper()
	previousMode, previousRecord := danteexec.DefaultExecMode, danteexec.DefaultRecordFile
	danteexec.DefaultExecMode, danteexec.DefaultRecordFile = mode, ""
	t.Cleanup(func() { danteexec.DefaultExecMode, danteexec.DefaultRecordFile = previousMode, previousRecord })
}

func fakeLoginDocker(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	script := `#!/bin/sh
printf '%s\n' "$@" > "$AUTH_TEST_DIR/args"
env > "$AUTH_TEST_DIR/env"
cat > "$AUTH_TEST_DIR/stdin"
# A failed tool may echo the credential; callers must discard its output.
cat "$AUTH_TEST_DIR/stdin"
cat "$AUTH_TEST_DIR/stdin" >&2
exit "${AUTH_TEST_EXIT:-0}"
`
	if err := os.WriteFile(filepath.Join(directory, "docker"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUTH_TEST_DIR", directory)
	t.Setenv("PATH", directory+":"+os.Getenv("PATH"))
	return directory
}

func assertLoginInput(t *testing.T, directory, key string) {
	t.Helper()
	args, err := os.ReadFile(filepath.Join(directory, "args"))
	if err != nil {
		t.Fatal(err)
	}
	if string(args) != "login\nnvcr.io\n--username\n$oauthtoken\n--password-stdin\n" {
		t.Fatalf("unexpected login command: %s", args)
	}
	input, err := os.ReadFile(filepath.Join(directory, "stdin"))
	if err != nil || string(input) != key+"\n" {
		t.Fatalf("key was not delivered through stdin: %v", err)
	}
	environment, err := os.ReadFile(filepath.Join(directory, "env"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(environment), key) || strings.Contains(string(args), key) {
		t.Fatal("Docker inherited the login key through arguments or environment")
	}
}

func TestRegistryAuthenticationPassesKeyOnlyOnStdin(t *testing.T) {
	for _, target := range []string{"local", "remote"} {
		for _, fail := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fail=%t", target, fail), func(t *testing.T) {
				authMode(t, "standard")
				directory := fakeLoginDocker(t)
				key := "dummy-ngc-$not-a-shell-expression-'quoted'"
				for _, name := range []string{"DSX_NVCR_KEY", "NGC_CLI_API_KEY", "NGC_PERSONAL_API_KEY", "DANTE_NGC_API_KEY"} {
					t.Setenv(name, key)
				}
				if fail {
					t.Setenv("AUTH_TEST_EXIT", "41")
				}
				config := cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: key}
				var err error
				if target == "local" {
					err = AuthenticateLocal(config)
				} else {
					err = AuthenticateRemote(config, func(script string, environment map[string]string) error {
						if strings.Contains(script, key) || environment[registryKeyVariable] != key {
							t.Fatal("remote login did not separate the credential from its script")
						}
						command := exec.Command("bash", "-c", script)
						command.Env = append(os.Environ(), registryKeyVariable+"="+environment[registryKeyVariable])
						output, err := command.CombinedOutput()
						if len(output) != 0 {
							t.Fatal("credential-bearing Docker output escaped the login script")
						}
						return err
					})
				}
				if (err != nil) != fail {
					t.Fatalf("login error=%v, expected failure=%t", err, fail)
				}
				if err != nil && strings.Contains(err.Error(), key) {
					t.Fatal("authentication error contains the key")
				}
				assertLoginInput(t, directory, key)
			})
		}
	}
}

func TestRegistryAuthenticationScopeAndDryRun(t *testing.T) {
	for _, test := range []struct {
		name, mode string
		config     cachetypes.Config
	}{
		{"existing Docker auth", "standard", cachetypes.Config{Repository: "nvcr.io/org/team"}},
		{"disabled cache", "standard", cachetypes.Config{NGCAPIKey: "dummy-secret"}},
		{"different registry", "standard", cachetypes.Config{Repository: "registry.example/ns", NGCAPIKey: "dummy-secret"}},
		{"lookalike host", "standard", cachetypes.Config{Repository: "nvcr.io.example/ns", NGCAPIKey: "dummy-secret"}},
		{"dry run", "dry-run", cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: "dummy-secret"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			authMode(t, test.mode)
			directory := fakeLoginDocker(t)
			danteexec.DefaultRecordFile = filepath.Join(directory, "actions.jsonl")
			if err := AuthenticateLocal(test.config); err != nil {
				t.Fatal(err)
			}
			if err := AuthenticateRemote(test.config, func(string, map[string]string) error {
				t.Fatal("unexpected remote login")
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(directory, "args")); !os.IsNotExist(err) {
				t.Fatal("unexpected Docker login")
			}
			if test.mode == "dry-run" {
				events, err := os.ReadFile(danteexec.DefaultRecordFile)
				if err != nil || !strings.Contains(string(events), "authenticate DSX image registry") || strings.Contains(string(events), "dummy-secret") {
					t.Fatalf("invalid credential-free dry-run record: %v", err)
				}
			}
		})
	}
}

func TestRegistryAuthenticationPerImageNVCRAndInvalidKeys(t *testing.T) {
	authMode(t, "standard")
	config := cachetypes.Config{Repository: "registry.example/ns", NGCAPIKey: "dummy-secret", Images: map[string]cachetypes.Reference{
		"service": {Repository: "nvcr.io/org/team"},
	}}
	called := false
	err := AuthenticateRemote(config, func(script string, env map[string]string) error {
		called = true
		return fmt.Errorf("transport output containing %s", env[registryKeyVariable])
	})
	if !called || err == nil || strings.Contains(err.Error(), config.NGCAPIKey) {
		t.Fatal("per-image NVCR authentication or error redaction failed")
	}
	for _, key := range []string{"first\nsecond", "first\rsecond", "first\x00second"} {
		config.NGCAPIKey = key
		if err := AuthenticateLocal(config); err == nil {
			t.Fatal("invalid multiline key was accepted")
		}
	}
}
