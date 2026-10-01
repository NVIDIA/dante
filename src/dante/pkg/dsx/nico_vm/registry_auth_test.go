// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestVMRegistryAuthFailureStopsBeforeStagingOrBuild(t *testing.T) {
	for _, deploy := range []bool{false, true} {
		name := "support-images"
		if deploy {
			name = "deploy"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			trace := filepath.Join(dir, "commands")
			body := `#!/bin/bash
printf '%s\n' "$*" >>"$AUTH_TEST_TRACE"
[[ $1 == login ]] || exit 25
value=$(cat)
[[ $value == fake-ngc-key-for-test ]] || exit 26
exit 23
`
			if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(body), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			t.Setenv("AUTH_TEST_TRACE", trace)
			previous := danteexec.DefaultExecMode
			danteexec.DefaultExecMode = "standard"
			t.Cleanup(func() { danteexec.DefaultExecMode = previous })
			working := filepath.Join(dir, "not-staged")
			config := cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: "fake-ngc-key-for-test"}
			client := NewLocalClient()
			var err error
			if deploy {
				_, err = client.Deploy(DeployRequest{WorkingDirectory: working, InfraControllerPath: "/absent/source", KubeconfigPath: "/absent/kubeconfig", ImageRegistry: config})
			} else {
				_, err = client.BuildSupportImages(BuildSupportImagesRequest{WorkingDirectory: working, InfraControllerPath: "/absent/source", Registry: "localhost:5000/nico", HardwareShimBinary: "/absent/shim", ImageRegistry: config})
			}
			if err == nil {
				t.Fatal("expected authentication failure")
			}
			if strings.Contains(err.Error(), config.NGCAPIKey) {
				t.Fatal("authentication error leaked key")
			}
			data, readErr := os.ReadFile(trace)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if !strings.HasPrefix(string(data), "login ") || strings.Count(string(data), "\n") != 1 || strings.Contains(string(data), config.NGCAPIKey) {
				t.Fatalf("unexpected registry operations: %s", data)
			}
			if _, statErr := os.Stat(working); !os.IsNotExist(statErr) {
				t.Fatalf("failed authentication staged build files: %v", statErr)
			}
		})
	}
}

func TestVMRemoteRegistryAuthAllowsBlankAndDryRunWithoutSSH(t *testing.T) {
	previous := danteexec.DefaultExecMode
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	client := NewClient(nil)
	danteexec.DefaultExecMode = "standard"
	if err := client.authenticateImageRegistry(cachetypes.Config{Repository: "nvcr.io/org/team"}); err != nil {
		t.Fatal(err)
	}
	danteexec.DefaultExecMode = "dry-run"
	if err := client.authenticateImageRegistry(cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: "fake-dry-run-key"}); err != nil {
		t.Fatal(err)
	}
}
