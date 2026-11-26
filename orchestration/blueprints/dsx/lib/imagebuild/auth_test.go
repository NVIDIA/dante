// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	buildtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
)

func TestAuthenticationFailureStopsLocalImagesBeforeProbeOrSource(t *testing.T) {
	const key = "test-ngc-key"
	config := cachetypes.Config{Repository: DefaultRegistry, NGCAPIKey: key}
	directory := t.TempDir()
	logPath := filepath.Join(directory, "commands")
	if err := os.WriteFile(filepath.Join(directory, "docker"), []byte("#!/bin/sh\nprintf '%s\\n' \"$1\" >> \"$AUTH_TEST_LOG\"\n[ \"$1\" = login ] || exit 99\nIFS= read -r password\n[ \"$password\" = test-ngc-key ] || exit 98\nprintf 'stdin-ok\\n' >> \"$AUTH_TEST_LOG\"\nexit 17\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("AUTH_TEST_LOG", logPath)
	noBuild := func(string, string, ...string) (string, error) {
		t.Fatal("registry probe or source command ran after failed login")
		return "", nil
	}
	for name, run := range map[string]func() error{
		"components": func() error {
			_, err := build(nil, noBuild, "", buildtypes.Options{ImageRegistry: config}, Exchange)
			return err
		},
		"Stratum": func() error {
			_, err := buildStratumSim(nil, noBuild, StratumOptions{ImageRegistry: config})
			return err
		},
		"Stratum compiler": func() error {
			_, err := prepareStratumBuilder(noBuild, StratumBuilderRequest{Revision: strings.Repeat("a", 40), Platform: "linux/arm64", ImageRegistry: config})
			return err
		},
		"local publication target": func() error {
			_, err := buildSource(localTarget{}, noBuild, "https://example.com/source.git", buildtypes.Options{GitRef: "v1.2.3", ImageRegistry: config}, Exchange, nil)
			return err
		},
		"local NICo client publication target": func() error {
			_, err := buildSource(nico.NewClient(""), noBuild, "https://example.com/source.git", buildtypes.Options{GitRef: "v1.2.3", ImageRegistry: config}, Exchange, nil)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := run()
			if err == nil || !strings.Contains(err.Error(), "authentication failed") || strings.Contains(err.Error(), key) {
				t.Fatalf("unexpected authentication error: %v", err)
			}
		})
	}
	commands, err := os.ReadFile(logPath)
	if err != nil || string(commands) != strings.Repeat("login\nstdin-ok\n", 5) {
		t.Fatalf("unexpected Docker commands %q: %v", commands, err)
	}
}

type rejectingAuthTarget struct {
	fakeTarget
	t     *testing.T
	key   string
	calls int
}

func (target *rejectingAuthTarget) RunScript(script string, env map[string]string) error {
	target.calls++
	if !strings.Contains(script, "docker login") || strings.Contains(script, target.key) {
		target.t.Fatal("authentication did not use a credential-free login script")
	}
	if len(env) != 1 {
		target.t.Fatal("authentication did not use the dedicated secret transport")
	}
	for _, value := range env {
		if value != target.key {
			target.t.Fatal("wrong authentication transport value")
		}
	}
	return errors.New(target.key)
}

func TestRemotePublicationAuthenticatesBeforeSourceAndRedactsErrors(t *testing.T) {
	target := &rejectingAuthTarget{t: t, key: "test-remote-ngc-key"}
	_, err := buildSource(target, func(string, string, ...string) (string, error) {
		t.Fatal("source work ran after remote authentication failed")
		return "", nil
	}, "https://example.com/source.git", buildtypes.Options{GitRef: "v1.2.3", ImageRegistry: cachetypes.Config{NGCAPIKey: target.key}}, Exchange, nil)
	if err == nil || !strings.Contains(err.Error(), "authentication failed") || strings.Contains(err.Error(), target.key) || target.calls != 1 {
		t.Fatalf("calls=%d error=%v", target.calls, err)
	}
}
