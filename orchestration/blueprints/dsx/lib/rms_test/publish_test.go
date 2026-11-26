// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func TestPublishCachedTestImagesNeedsNoSource(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "commands")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$IMAGE_TEST_LOG\"\ncase \"$1\" in manifest|pull|tag) exit 0;; image) printf 'linux/arm64\\n';; *) echo unexpected command >&2; exit 1;; esac\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("IMAGE_TEST_LOG", log)
	refs, err := PublishImages(context.Background(), PublishImagesRequest{ImageRegistry: cachetypes.Config{Repository: "registry.example/team"}, RMSRevision: strings.Repeat("a", 40), DeviceRevision: strings.Repeat("b", 40)})
	if err != nil {
		t.Fatal(err)
	}
	if refs["rms-test-service"] != "registry.example/team/rms-test-service:aaaaaaaaaaaa" || refs["rms-test-device-environment"] != "registry.example/team/rms-test-device-environment:bbbbbbbbbbbb" || refs["rms-test-runner"] != "registry.example/team/dante-local-run:0.0.1" {
		t.Fatalf("refs=%v", refs)
	}
	commands, _ := os.ReadFile(log)
	if strings.Count(string(commands), "pull --platform linux/arm64") != 3 {
		t.Fatalf("commands=%s", commands)
	}
}

func TestRegistryErrorsAbortTestImageBuild(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$1\" in manifest) echo unauthorized >&2; exit 1;; *) echo unexpected-build >&2;exit 99;; esac\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err := PublishImages(context.Background(), PublishImagesRequest{ImageRegistry: cachetypes.Config{Repository: "registry.example/team"}, Images: []string{"rms-test-runner"}})
	if err == nil || !strings.Contains(err.Error(), "pull cached image") {
		t.Fatalf("error=%v", err)
	}
}

func TestAuthenticationFailureStopsRMSTestImageProbe(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "commands")
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nprintf '%s\\n' \"$1\" >> \"$AUTH_TEST_LOG\"\nexit 17\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("AUTH_TEST_LOG", log)
	_, err := PublishImages(context.Background(), PublishImagesRequest{ImageRegistry: cachetypes.Config{Repository: "nvcr.io/org/team", NGCAPIKey: "test-ngc-key"}, Images: []string{"rms-test-runner"}})
	if err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("unexpected error: %v", err)
	}
	commands, _ := os.ReadFile(log)
	if string(commands) != "login\n" {
		t.Fatalf("unexpected Docker commands: %q", commands)
	}
}
