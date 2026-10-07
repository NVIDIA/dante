// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"io"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/nvidia/dante/src/vm/internal/artifactcache"
)

func TestArtifactsBundleRestoresOnlyTheSelectedInputAlias(t *testing.T) {
	server := httptest.NewServer(registry.New(registry.Logger(log.New(io.Discard, "", 0))))
	defer server.Close()
	repository := strings.TrimPrefix(server.URL, "http://") + "/cache"
	state := artifactCLIState(t, repository, true)
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "helper"), []byte("published helper"), 0755); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("a", 64)
	if code, _, stderr := runArtifactCLI(t, state, "push", "--kind", "helpers", "--key", key, "--directory", source); code != 0 {
		t.Fatalf("canonical fixture publication failed: code=%d stderr=%s", code, stderr)
	}
	canonical, err := (artifactcache.Config{Repository: repository}).Reference("helpers", key)
	if err != nil {
		t.Fatal(err)
	}
	image, err := remote.Image(canonical)
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"bundle-1.0.3", strings.Repeat("A", 128)} {
		t.Run(tag, func(t *testing.T) {
			reader := artifactCLIState(t, repository, false)
			config := "artifact-registry: " + repository + "\nartifact-publish: false\nartifact-tag: " + tag + "\n"
			if err := os.WriteFile(filepath.Join(reader, ".vm.cfg"), []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			destination := filepath.Join(t.TempDir(), "restored")
			arguments := []string{"restore", "--kind", "helpers", "--key", key, "--directory", destination}
			if code, _, stderr := runArtifactCLI(t, reader, arguments...); code != 3 {
				t.Fatalf("bundle miss must not select the available canonical tag: code=%d stderr=%s", code, stderr)
			}
			selection := artifactcache.Config{Repository: repository, Tag: tag}
			alias, err := selection.Reference("helpers", key)
			if err != nil {
				t.Fatal(err)
			}
			// Publication creates a second reference to the canonical bytes.
			if err := remote.Write(alias, image); err != nil {
				t.Fatal(err)
			}
			if code, _, stderr := runArtifactCLI(t, reader, arguments...); code != 0 {
				t.Fatalf("bundle restore failed: code=%d stderr=%s", code, stderr)
			}
			content, err := os.ReadFile(filepath.Join(destination, "helper"))
			if err != nil || string(content) != "published helper" {
				t.Fatalf("bundle bytes changed: %q %v", content, err)
			}
			otherKey := strings.Repeat("b", 64)
			missing := filepath.Join(t.TempDir(), "missing")
			if code, _, stderr := runArtifactCLI(t, reader, "restore", "--key", otherKey, "--directory", missing); code != 3 {
				t.Fatalf("different build inputs reused the selected bundle: code=%d stderr=%s", code, stderr)
			}
			// A wrongly labelled alias must fail verification, not fall back to
			// building or silently accept another input's artifact.
			wrong, err := selection.Reference("helpers", otherKey)
			if err != nil {
				t.Fatal(err)
			}
			if err := remote.Write(wrong, image); err != nil {
				t.Fatal(err)
			}
			if code, _, stderr := runArtifactCLI(t, reader, "restore", "--key", otherKey, "--directory", missing); code == 0 || code == 3 || stderr == "" {
				t.Fatalf("mismatched bundle identity was accepted: code=%d stderr=%s", code, stderr)
			}
			if _, err := os.Stat(missing); !os.IsNotExist(err) {
				t.Fatalf("failed bundle restore wrote output: %v", err)
			}
			if err := os.WriteFile(filepath.Join(reader, ".vm.cfg"), []byte(strings.Replace(config, "artifact-publish: false", "artifact-publish: true", 1)), 0600); err != nil {
				t.Fatal(err)
			}
			if code, _, stderr := runArtifactCLI(t, reader, "push", "--key", key, "--directory", source); code == 0 || stderr == "" {
				t.Fatalf("bundle publication was allowed: code=%d stderr=%s", code, stderr)
			}
		})
	}
}
