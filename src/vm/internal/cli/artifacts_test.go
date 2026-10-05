// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/nvidia/dante/src/vm/internal/invocation"
)

func runArtifactCLI(t *testing.T, state string, arguments ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	command := New(&stdout, &stderr)
	ctx := invocation.WithProcessState(context.Background(), state, []string{})
	code := command.Run(ctx, append([]string{"--state-dir", state, "artifacts"}, arguments...))
	return code, strings.TrimSpace(stdout.String()), stderr.String()
}

func artifactCLIState(t *testing.T, repository string, publish bool) string {
	t.Helper()
	state := t.TempDir()
	config := fmt.Sprintf("artifact-registry: %q\nartifact-publish: %t\n", repository, publish)
	if err := os.WriteFile(filepath.Join(state, ".vm.cfg"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestArtifactsKeyResolvesExplicitSymlinkAndHashesItsContents(t *testing.T) {
	root := t.TempDir()
	tool := filepath.Join(root, "compiler-v1")
	alias := filepath.Join(root, "compiler")
	if err := os.WriteFile(tool, []byte("first compiler"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("compiler-v1", alias); err != nil {
		t.Fatal(err)
	}
	code, direct, stderr := runArtifactCLI(t, root, "key", "--input", tool, "--arg", "flags=-s,-w")
	if code != 0 || !strings.HasPrefix(direct, "sha256:") || len(direct) != 71 {
		t.Fatalf("direct input key failed: code=%d stderr=%s", code, stderr)
	}
	code, linked, stderr := runArtifactCLI(t, root, "key", "--input", alias, "--arg", "flags=-s,-w")
	if code != 0 || linked != direct {
		t.Fatalf("explicit tool symlink did not identify the same bytes: code=%d stderr=%s", code, stderr)
	}
	if err := os.WriteFile(tool, []byte("second compiler"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, changed, stderr := runArtifactCLI(t, root, "key", "--input", alias, "--arg", "flags=-s,-w")
	if code != 0 || changed == linked {
		t.Fatalf("changed tool contents did not invalidate key: code=%d stderr=%s", code, stderr)
	}
}

func TestArtifactsKeyRejectsNestedSymlinkAndInvalidArguments(t *testing.T) {
	root := t.TempDir()
	tree := filepath.Join(root, "tree")
	if err := os.Mkdir(tree, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "outside"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside", filepath.Join(tree, "nested-link")); err != nil {
		t.Fatal(err)
	}
	for _, arguments := range [][]string{
		{"key", "--input", tree},
		{"key", "--arg", "only=arguments"},
		{"key", "--input", filepath.Join(root, "outside"), "--arg", "artifact:os=override"},
		{"key", "--input", filepath.Join(root, "outside"), "--arg", "duplicate=first", "--arg", "duplicate=second"},
	} {
		code, stdout, stderr := runArtifactCLI(t, root, arguments...)
		if code == 0 || code == 3 || stdout != "" || stderr == "" {
			t.Fatalf("invalid key input did not fail: code=%d stdout=%s stderr=%s", code, stdout, stderr)
		}
	}
}

func TestArtifactsRestoreMissPushAndHitExitCodes(t *testing.T) {
	server := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	defer server.Close()
	state := artifactCLIState(t, strings.TrimPrefix(server.URL, "http://")+"/cache", true)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "helper"), []byte("published helper"), 0o755); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("a", 64)
	destination := filepath.Join(t.TempDir(), "restored")
	arguments := []string{"restore", "--kind", "helpers", "--key", key, "--directory", destination}
	if code, _, stderr := runArtifactCLI(t, state, arguments...); code != 3 || stderr != "" {
		t.Fatalf("missing manifest must return 3: code=%d stderr=%s", code, stderr)
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("cache miss created destination: %v", err)
	}
	if code, _, stderr := runArtifactCLI(t, state, "push", "--kind", "helpers", "--key", key, "--directory", source); code != 0 {
		t.Fatalf("artifact push failed: code=%d stderr=%s", code, stderr)
	}
	if code, _, stderr := runArtifactCLI(t, state, arguments...); code != 0 {
		t.Fatalf("available artifact must return 0: code=%d stderr=%s", code, stderr)
	}
	content, err := os.ReadFile(filepath.Join(destination, "helper"))
	if err != nil || string(content) != "published helper" {
		t.Fatalf("restored artifact differs: %v", err)
	}
}

func TestArtifactsDisabledAndReadOnlyCommandsAvoidRegistry(t *testing.T) {
	key := strings.Repeat("a", 64)
	state := artifactCLIState(t, "", false)
	destination := filepath.Join(t.TempDir(), "missing")
	for _, scenario := range []struct {
		operation string
		want      int
	}{{"restore", 3}, {"push", 0}} {
		code, _, stderr := runArtifactCLI(t, state, scenario.operation, "--key", key, "--directory", destination)
		if code != scenario.want || stderr != "" {
			t.Fatalf("disabled %s: code=%d stderr=%s", scenario.operation, code, stderr)
		}
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	state = artifactCLIState(t, strings.TrimPrefix(server.URL, "http://")+"/cache", false)
	if code, _, stderr := runArtifactCLI(t, state, "push", "--key", key, "--directory", destination); code != 0 || requests.Load() != 0 {
		t.Fatalf("read-only push must be a no-op: code=%d requests=%d stderr=%s", code, requests.Load(), stderr)
	}
}

func TestArtifactsRegistryFailuresNeverReturnMiss(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		status     int
		missingAPI bool
	}{
		{"unauthorized", http.StatusUnauthorized, false},
		{"forbidden", http.StatusForbidden, false},
		{"server-error", http.StatusInternalServerError, false},
		{"missing-registry-api", http.StatusNotFound, true},
		{"invalid-manifest", http.StatusOK, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v2/" && !scenario.missingAPI {
					w.WriteHeader(http.StatusOK)
					return
				}
				w.WriteHeader(scenario.status)
				fmt.Fprint(w, "invalid registry response")
			}))
			defer server.Close()
			state := artifactCLIState(t, strings.TrimPrefix(server.URL, "http://")+"/cache", false)
			destination := filepath.Join(t.TempDir(), "restored")
			code, _, stderr := runArtifactCLI(t, state, "restore", "--key", strings.Repeat("a", 64), "--directory", destination)
			if code == 0 || code == 3 || stderr == "" {
				t.Fatalf("registry failure became success/miss: code=%d stderr=%s", code, stderr)
			}
			if _, err := os.Stat(destination); !os.IsNotExist(err) {
				t.Fatalf("failed restore created output: %v", err)
			}
		})
	}
}

func TestArtifactsMissingConfigBlobIsFailure(t *testing.T) {
	backing := registry.New(registry.Logger(log.New(io.Discard, "", 0)))
	var missingBlobs atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if missingBlobs.Load() && strings.Contains(r.URL.Path, "/blobs/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		backing.ServeHTTP(w, r)
	}))
	defer server.Close()
	state := artifactCLIState(t, strings.TrimPrefix(server.URL, "http://")+"/cache", true)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "helper"), []byte("helper"), 0o755); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("b", 64)
	if code, _, stderr := runArtifactCLI(t, state, "push", "--key", key, "--directory", source); code != 0 {
		t.Fatalf("fixture publication failed: code=%d stderr=%s", code, stderr)
	}
	missingBlobs.Store(true)
	destination := filepath.Join(t.TempDir(), "restored")
	code, _, stderr := runArtifactCLI(t, state, "restore", "--key", key, "--directory", destination)
	if code == 0 || code == 3 || stderr == "" {
		t.Fatalf("missing config blob became success/miss: code=%d stderr=%s", code, stderr)
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("corrupt restore created output: %v", err)
	}
}
