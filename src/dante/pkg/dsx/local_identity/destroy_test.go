// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package local_identity

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDestroyRemovesContainersAndPurgesOnlyWhenAsked(t *testing.T) {
	for _, purge := range []bool{false, true} {
		remote := &fakeRemote{}
		result, err := Client{remote: remote}.Destroy(context.Background(), DestroyRequest{DataDir: "/var/lib/dante/local-identity", Purge: purge})
		if err != nil {
			t.Fatal(err)
		}
		if len(remote.scripts) != 1 || remote.scripts[0] != stopScript {
			t.Fatalf("scripts = %d", len(remote.scripts))
		}
		env := remote.env[0]
		if env["IDENTITY_DIR"] != "/var/lib/dante/local-identity" || env["PURGE"] != map[bool]string{false: "false", true: "true"}[purge] {
			t.Fatalf("env = %v", env)
		}
		if result.Validation != "removed" || result.Purge != purge || len(result.Containers) != 2 {
			t.Fatalf("result = %+v", result)
		}
	}
}

func TestDestroyDryRunDoesNotTouchTheHost(t *testing.T) {
	remote := &fakeRemote{}
	result, err := Client{DryRun: true, remote: remote}.Destroy(context.Background(), DestroyRequest{DataDir: "/var/lib/dante/local-identity", Purge: true})
	if err != nil || result.Validation != "dry-run" || len(remote.scripts) != 0 {
		t.Fatalf("result = %+v, err = %v, scripts = %d", result, err, len(remote.scripts))
	}
}

func TestDestroyRefusesUnsafeDataDirectories(t *testing.T) {
	for _, dir := range []string{"", "/", "/var", "relative/dir", "/var/lib/../..", "/var/lib/dante dir", "/var/lib/$HOME"} {
		_, err := Client{remote: &fakeRemote{}}.Destroy(context.Background(), DestroyRequest{DataDir: dir, Purge: true})
		if err == nil || !strings.Contains(err.Error(), "data_dir") {
			t.Fatalf("%q: err = %v", dir, err)
		}
	}
}

func TestDestroyFailsWhenAStopFails(t *testing.T) {
	remote := &fakeRemote{runErr: errors.New("local-identity: dante-local-openbao is still present after removal")}
	result, err := Client{remote: remote}.Destroy(context.Background(), DestroyRequest{DataDir: "/var/lib/dante/local-identity", Purge: true})
	if err == nil || !strings.Contains(err.Error(), "still present") || result.Validation == "removed" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
}

func TestStopScriptOwnsVerifiesAndPurgesLast(t *testing.T) {
	// Ownership: only containers that mount IDENTITY_DIR are removed. Each
	// removal is checked, and the purge runs after both containers are gone,
	// so a failed stop keeps the state for a retry.
	for _, want := range []string{`case "$source" in "$D"/*)`, `is still present after removal`, `--one-file-system`, `is still present after purge`, "set -euo pipefail"} {
		if !strings.Contains(stopScript, want) {
			t.Fatalf("stop.sh lacks %q", want)
		}
	}
	if strings.Index(stopScript, "docker rm -f") > strings.Index(stopScript, "rm -rf") {
		t.Fatal("stop.sh purges before it removes the containers")
	}
}
