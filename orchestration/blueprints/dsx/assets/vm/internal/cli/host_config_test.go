// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/nvidia/dante/src/vm/internal/app"
)

func TestHostSetupLoadsArtifactConfigWithoutOpeningVMState(t *testing.T) {
	for _, explicit := range []bool{true, false} {
		name := "working-directory"
		if explicit {
			name = "explicit-state-directory"
		}
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			const repository = "registry.example/team/cache"
			if err := os.WriteFile(filepath.Join(project, ".vm.cfg"), []byte("artifact-registry: "+repository+"\nartifact-publish: true\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			args := []string{"host", "setup", "--apply", "--native-devices", "--skip-deps", "--user-id", "1000"}
			if explicit {
				args = append([]string{"--state-dir", project}, args...)
			} else {
				t.Chdir(project)
			}
			var stdout, stderr bytes.Buffer
			called := false
			command := NewWithRuntimeFactory(&stdout, &stderr, func(_ context.Context, scope app.Scope) (app.Runtime, error) {
				if !scope.ProcessOnly || scope.StateDir != "" || scope.DaemonRequest {
					t.Fatalf("host setup opened stateful or daemon runtime: %+v", scope)
				}
				if scope.VMDConfig.ArtifactRegistry != repository || !scope.VMDConfig.ArtifactPublish {
					t.Fatalf("host setup lost the selected project's artifact configuration: %+v", scope.VMDConfig)
				}
				return app.Runtime{Host: app.HostService{Setup: func(_ context.Context, request app.HostSetupRequest) (app.HostSetupResponse, error) {
					called = true
					if !request.Apply || !request.NativeDevices || !request.SkipDeps || request.UserID != 1000 {
						t.Fatalf("host setup options changed: %+v", request)
					}
					return app.HostSetupResponse{}, nil
				}}}, nil
			})
			if code := command.Run(context.Background(), args); code != 0 || !called {
				t.Fatalf("host setup failed: code=%d called=%t stderr=%s", code, called, stderr.String())
			}
			entries, err := os.ReadDir(project)
			if err != nil || len(entries) != 1 || entries[0].Name() != ".vm.cfg" {
				t.Fatalf("host setup created VM state while reading project configuration: entries=%v error=%v", entries, err)
			}
		})
	}
}

func TestHostSetupRejectsInvalidArtifactConfigBeforeRuntime(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, ".vm.cfg"), []byte("artifact-registry: https://registry.example/team\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	command := NewWithRuntimeFactory(&stdout, &stderr, func(context.Context, app.Scope) (app.Runtime, error) {
		t.Fatal("host setup reached runtime with an invalid artifact registry")
		return app.Runtime{}, nil
	})
	if code := command.Run(context.Background(), []string{"--state-dir", project, "host", "setup", "--native-devices"}); code == 0 {
		t.Fatal("host setup accepted invalid artifact configuration")
	}
}
